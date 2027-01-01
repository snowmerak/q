package acp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	llmprovider "github.com/snowmerak/q/v3/pkg/llm"
)

type pipeTransport struct {
	net.Conn
	reader *bufio.Scanner
}

func (p *pipeTransport) ReadMessage() ([]byte, error) {
	if p.reader.Scan() {
		return bytes.Clone(p.reader.Bytes()), nil
	}
	if err := p.reader.Err(); err != nil {
		return nil, err
	}
	return nil, io.EOF
}

func (p *pipeTransport) WriteMessage(data []byte) error {
	_, err := p.Write(append(data, '\n'))
	return err
}

func agentPipe(t *testing.T) (transport, *pipeTransport) {
	t.Helper()
	client, agent := net.Pipe()
	t.Cleanup(func() { _ = client.Close(); _ = agent.Close() })
	return &pipeTransport{client, bufio.NewScanner(client)}, &pipeTransport{agent, bufio.NewScanner(agent)}
}

func newTestProvider(t *testing.T, opts ...Option) (*Provider, *pipeTransport) {
	t.Helper()
	client, agent := agentPipe(t)
	p := New(append(opts, withTransportFactory(func() (transport, error) { return client, nil }))...)
	t.Cleanup(func() { _ = p.Close() })
	return p, agent
}

func (p *pipeTransport) next(t *testing.T, method string) rpcMessage {
	t.Helper()
	_ = p.SetReadDeadline(time.Now().Add(5 * time.Second))
	data, err := p.ReadMessage()
	if err != nil {
		t.Fatalf("waiting for %q: %v", method, err)
	}
	var message rpcMessage
	if err := json.Unmarshal(data, &message); err != nil {
		t.Fatal(err)
	}
	if message.Version != "2.0" || message.Method != method {
		t.Fatalf("waiting for %q, got %s", method, data)
	}
	return message
}

func (p *pipeTransport) send(t *testing.T, data string) {
	t.Helper()
	var wire bytes.Buffer
	if err := json.Compact(&wire, []byte(data)); err != nil {
		t.Fatalf("invalid agent message %s: %v", data, err)
	}
	_ = p.SetWriteDeadline(time.Now().Add(5 * time.Second))
	if err := p.WriteMessage(wire.Bytes()); err != nil {
		t.Fatal(err)
	}
}

func (p *pipeTransport) respond(t *testing.T, req rpcMessage, result string) {
	t.Helper()
	if len(req.ID) == 0 {
		t.Fatalf("%s: expected request ID", req.Method)
	}
	p.send(t, fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":%s}`, req.ID, result))
}

func (p *pipeTransport) initialize(t *testing.T, canClose bool, name, version string) {
	t.Helper()
	init := p.next(t, "initialize")
	assertJSON(t, init.Params, fmt.Sprintf(`{
		"protocolVersion":1,"clientInfo":{"name":%q,"version":%q},
		"clientCapabilities":{"fs":{"readTextFile":false,"writeTextFile":false},"terminal":false}
	}`, name, version))
	result := `{"protocolVersion":1,"agentInfo":{"name":"fake-agent","version":"4.2"}`
	if canClose {
		result += `,"agentCapabilities":{"sessionCapabilities":{"close":{}}}`
	}
	p.respond(t, init, result+"}")
}

func (p *pipeTransport) session(t *testing.T, cwd, result string) {
	t.Helper()
	req := p.next(t, "session/new")
	encodedCWD, _ := json.Marshal(cwd)
	assertJSON(t, req.Params, fmt.Sprintf(`{"cwd":%s,"mcpServers":[]}`, encodedCWD))
	p.respond(t, req, result)
}

func (p *pipeTransport) update(t *testing.T, sid, update string) {
	t.Helper()
	p.send(t, fmt.Sprintf(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":%q,"update":%s}}`, sid, update))
}

func (p *pipeTransport) prompt(t *testing.T, sid, text string) rpcMessage {
	t.Helper()
	prompt := p.next(t, "session/prompt")
	assertJSON(t, prompt.Params, fmt.Sprintf(`{"sessionId":%q,"prompt":[{"type":"text","text":%q}]}`, sid, text))
	return prompt
}

func (p *pipeTransport) closeSession(t *testing.T, sid string) {
	t.Helper()
	req := p.next(t, "session/close")
	assertJSON(t, req.Params, fmt.Sprintf(`{"sessionId":%q}`, sid))
	p.respond(t, req, "{}")
}

func assertJSON(t *testing.T, got json.RawMessage, want string) {
	t.Helper()
	canonical := func(raw []byte) []byte {
		var data any
		if err := json.Unmarshal(raw, &data); err != nil {
			t.Fatalf("decode %s: %v", raw, err)
		}
		value, _ := json.Marshal(data)
		return value
	}
	if !bytes.Equal(canonical(got), canonical([]byte(want))) {
		t.Fatalf("got %s, want %s", got, want)
	}
}

type asyncResult[T any] struct {
	value T
	err   error
}

func startAsync[T any](fn func() (T, error)) <-chan asyncResult[T] {
	result := make(chan asyncResult[T], 1)
	go func() {
		value, err := fn()
		result <- asyncResult[T]{value, err}
	}()
	return result
}

func waitResult[T any](t *testing.T, result <-chan asyncResult[T]) asyncResult[T] {
	t.Helper()
	select {
	case value := <-result:
		return value
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for provider")
		return asyncResult[T]{}
	}
}

func mustResult[T any](t *testing.T, result <-chan asyncResult[T]) T {
	t.Helper()
	value := waitResult(t, result)
	if value.err != nil {
		t.Fatal(value.err)
	}
	return value.value
}

func TestListModels(t *testing.T) {
	const options = `
		{"id":"models-v1","category":"model","type":"select","currentValue":"neon",
		 "options":[{"group":"group-1","name":"Agent models","options":[{"value":"neon","name":"Neon"},{"value":"relay","name":"Relay"}]}]},
		{"id":"thought_level","category":"thought_level","currentValue":"high","options":[{"value":"high"},{"value":"low"},{"value":"medium"}]},
		{"id":"mode-v1","category":"mode","currentValue":"plan","options":[{"value":"plan"},{"value":"write"}]}
	`
	for _, tt := range []struct {
		name, sessionMetadata, configuredModel, defaultMode string
		models, modes                                       []string
		efforts                                             [][]string
	}{
		{
			name: "per-model variants", sessionMetadata: `,"configOptions":[` + options + `],
				"models":{"availableModels":[{"modelId":"neon-high"},{"modelId":"neon-medium"},{"modelId":"relay"}]},
				"modes":{"availableModes":[{"id":"legacy"}],"currentModeId":"legacy"}`,
			models: []string{"neon", "relay"}, modes: []string{"plan", "write"}, defaultMode: "plan",
			efforts: [][]string{{"high", "medium"}, nil},
		},
		{
			name: "uniform efforts without variants", sessionMetadata: `,"configOptions":[` + options + `],
				"models":{"availableModels":[{"modelId":"neon"}]}`,
			models: []string{"neon", "relay"}, modes: []string{"plan", "write"}, defaultMode: "plan",
			efforts: [][]string{{"high", "low", "medium"}, {"high", "low", "medium"}},
		},
		{
			name: "legacy metadata", sessionMetadata: `,
				"models":{"availableModels":[{"modelId":"legacy"}],"currentModelId":"legacy"},
				"modes":{"availableModes":[{"id":"ask"}],"currentModeId":"ask"}`,
			models: []string{"legacy"}, modes: []string{"ask"}, defaultMode: "ask", efforts: [][]string{nil},
		},
		{name: "configured fallback", configuredModel: "custom", models: []string{"custom"}, efforts: [][]string{nil}},
		{name: "default fallback", models: []string{"default"}, efforts: [][]string{nil}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cwd := t.TempDir()
			p, agent := newTestProvider(t, WithWorkingDirectory(cwd), WithModel(tt.configuredModel), WithClientInfo("client", "3"))
			listed := startAsync(func() ([]llmprovider.Model, error) { return p.ListModels(t.Context()) })
			agent.initialize(t, true, "client", "3")
			agent.session(t, cwd, `{"sessionId":"probe"`+tt.sessionMetadata+`}`)
			agent.closeSession(t, "probe")
			models := mustResult(t, listed)
			if len(models) != len(tt.models) {
				t.Fatalf("models = %+v", models)
			}
			for i, model := range models {
				if model.ID != tt.models[i] || model.Capabilities.ToolCalling == nil || *model.Capabilities.ToolCalling {
					t.Fatalf("model = %+v, capabilities = %+v", model, model.Capabilities)
				}
				reasoning := model.Capabilities.Reasoning
				if tt.efforts[i] == nil && reasoning != nil || tt.efforts[i] != nil &&
					(reasoning == nil || !reasoning.Supported || reasoning.Control != llmprovider.ReasoningControlEffort ||
						reasoning.DefaultEffort != "high" || !slices.Equal(reasoning.SupportedEfforts, tt.efforts[i])) {
					t.Fatalf("%s reasoning = %+v, want %v", model.ID, reasoning, tt.efforts[i])
				}
				acp := model.Capabilities.ACP
				if acp == nil || acp.AgentName != "fake-agent" || acp.AgentVersion != "4.2" ||
					!slices.Equal(acp.AvailableModes, tt.modes) || acp.DefaultMode != tt.defaultMode {
					t.Fatalf("%s ACP capabilities = %+v", model.ID, acp)
				}
			}
		})
	}
}

func user(text string) llmprovider.Message {
	return llmprovider.Message{Role: llmprovider.RoleUser, Content: text}
}

func TestStreamingAndConfigRefresh(t *testing.T) {
	p, agent := newTestProvider(t, WithModel("ignored"), WithMode("ignored"), WithWorkingDirectory("ignored"))
	streamed := startAsync(func() (llmprovider.Stream, error) {
		return p.ChatStream(t.Context(), llmprovider.ChatRequest{
			Model: "new", ReasoningEffort: "high", ACPMode: "plan", WorkingDirectory: os.TempDir(),
			Messages: []llmprovider.Message{
				{Role: llmprovider.RoleSystem, Content: "Instructions."}, user("Earlier question."),
				{Role: llmprovider.RoleAssistant, Content: "Earlier answer."}, user("New question."),
			},
		})
	})
	agent.initialize(t, false, "q", "3.0.0")
	agent.session(t, os.TempDir(), `{"sessionId":"turn","configOptions":[
		{"id":"model-id","category":"model","currentValue":"old"},
		{"id":"obsolete-effort","category":"thought_level","currentValue":"low"}]}`)
	setModel := agent.next(t, "session/set_config_option")
	assertJSON(t, setModel.Params, `{"sessionId":"turn","configId":"model-id","value":"new"}`)
	agent.respond(t, setModel, `{"configOptions":[
		{"id":"model-id","category":"model","currentValue":"new"},
		{"id":"effort","currentValue":"low"},{"id":"mode","currentValue":"code"}]}`)
	setEffort := agent.next(t, "session/set_config_option")
	assertJSON(t, setEffort.Params, `{"sessionId":"turn","configId":"effort","value":"high"}`)
	agent.respond(t, setEffort, `{"configOptions":[
		{"id":"model-id","category":"model","currentValue":"new"},
		{"id":"effort","currentValue":"high"},{"id":"mode","currentValue":"code"}]}`)
	setMode := agent.next(t, "session/set_config_option")
	assertJSON(t, setMode.Params, `{"sessionId":"turn","configId":"mode","value":"plan"}`)
	agent.respond(t, setMode, "{}")
	prompt := agent.prompt(t, "turn", "[System Instructions]\nInstructions.\n\n[User]\nEarlier question.\n\n[Assistant]\nEarlier answer.\n\n[User]\nNew question.")
	stream := mustResult(t, streamed)
	defer stream.Close()
	agent.update(t, "another-session", `{"sessionUpdate":"agent_message_chunk","content":"ignore me"}`)
	agent.update(t, "turn", `{"sessionUpdateType":"agent_thought_chunk","content":"Thinking."}`)
	agent.update(t, "turn", `{"sessionUpdate":"tool_call","toolCallId":"a","title":"Read notes","status":"pending"}`)
	agent.update(t, "turn", `{"sessionUpdate":"tool_call_update","toolCallId":"a","status":"pending"}`)
	agent.update(t, "turn", `{"sessionUpdate":"tool_call_update","toolCallId":"a","status":"completed"}`)
	agent.update(t, "turn", `{"sessionUpdate":"usage_update","usage":{"input_tokens":16,"output_tokens":4,"total_tokens":20,"cached_read_tokens":7,"cached_write_tokens":8}}`)
	agent.update(t, "turn", `{"sessionUpdate":"usage_update","used":82,"size":1024}`)
	agent.update(t, "turn", `{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Answer."}}`)
	agent.send(t, `{"jsonrpc":"2.0","id":"agent-call","method":"fs/read_text_file","params":{"sessionId":"turn"}}`)
	unknown := agent.next(t, "")
	if string(unknown.ID) != `"agent-call"` || unknown.Error == nil || unknown.Error.Code != -32601 || unknown.Error.Message != "method not found" {
		t.Fatalf("unknown agent call response = %+v", unknown)
	}
	agent.respond(t, prompt, `{"stopReason":"max_tokens","usage":{"inputTokens":16,"outputTokens":5,"totalTokens":21,"cachedReadTokens":7,"cachedWriteTokens":9}}`)

	var reasoning, content, finish, id string
	var usages []llmprovider.Usage
	for {
		chunk, err := stream.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if id == "" {
			id = chunk.ID
		}
		if id == "" || chunk.ID != id || chunk.ConversationID != "turn" || chunk.Model != "new" {
			t.Fatalf("chunk metadata = %+v", chunk)
		}
		for _, choice := range chunk.Choices {
			reasoning += choice.Delta.Reasoning
			content += choice.Delta.Content
			finish = choice.FinishReason
		}
		if chunk.Usage != nil {
			usages = append(usages, *chunk.Usage)
		}
	}
	if reasoning != "Thinking.[ACP Tool: Read notes (pending)]\n[ACP Tool: Read notes (completed)]\n" ||
		content != "Answer." || finish != "length" {
		t.Fatalf("got content %q, reasoning %q, finish %q", content, reasoning, finish)
	}
	if len(usages) != 2 {
		t.Fatalf("got usage %+v", usages)
	}
	for i, u := range usages {
		if u.PromptTokens != 16 || u.CompletionTokens != 4+i || u.TotalTokens != 20+i ||
			u.PromptDetails == nil || u.PromptDetails.CachedTokens != 7 || u.PromptDetails.CacheWriteTokens != 8+i {
			t.Fatalf("usage %d = %+v, details = %+v", i, u, u.PromptDetails)
		}
	}
}

func TestSessionReuseAndLegacyConfiguration(t *testing.T) {
	p, agent := newTestProvider(t, WithModel("new"), WithMode("plan"))
	run := func(req llmprovider.ChatRequest) <-chan asyncResult[*llmprovider.ChatResponse] {
		return startAsync(func() (*llmprovider.ChatResponse, error) { return p.Chat(t.Context(), req) })
	}
	answer := func(sid, text string, result <-chan asyncResult[*llmprovider.ChatResponse]) {
		prompt := agent.prompt(t, sid, text)
		agent.update(t, sid, `{"sessionUpdate":"agent_message_chunk","content":"reply"}`)
		agent.respond(t, prompt, `{"stopReason":"end_turn"}`)
		response := mustResult(t, result)
		if response.ConversationID != sid || response.Choices[0].FinishReason != "stop" ||
			response.Choices[0].Message.Content != "reply" {
			t.Fatalf("response = %+v", response)
		}
	}

	first := run(llmprovider.ChatRequest{ConversationID: "conv", Messages: []llmprovider.Message{user("first")}})
	agent.initialize(t, true, "q", "3.0.0")
	agent.session(t, os.TempDir(), `{"sessionId":"one","models":{"currentModelId":"old"},"modes":{"currentModeId":"ask"}}`)
	setModel := agent.next(t, "session/set_model")
	assertJSON(t, setModel.Params, `{"sessionId":"one","modelId":"new"}`)
	agent.respond(t, setModel, "{}")
	setMode := agent.next(t, "session/set_mode")
	assertJSON(t, setMode.Params, `{"sessionId":"one","modeId":"plan"}`)
	agent.respond(t, setMode, "{}")
	answer("one", "first", first)

	history := []llmprovider.Message{user("first"), {Role: llmprovider.RoleAssistant, Content: "reply"}, user("second")}
	answer("one", "second", run(llmprovider.ChatRequest{ConversationID: "conv", Messages: history}))
	history = append(history, user("third"))
	answer("one", "third", run(llmprovider.ChatRequest{Messages: history}))

	changed := run(llmprovider.ChatRequest{ConversationID: "conv", Messages: []llmprovider.Message{user("different")}})
	agent.closeSession(t, "one")
	agent.session(t, os.TempDir(), `{"sessionId":"two"}`)
	answer("two", "different", changed)

	cwd := t.TempDir()
	moved := run(llmprovider.ChatRequest{ConversationID: "conv", WorkingDirectory: cwd, Messages: []llmprovider.Message{user("different"), user("new cwd")}})
	agent.session(t, cwd, `{"sessionId":"three"}`)
	answer("three", "[User]\ndifferent\n\n[User]\nnew cwd", moved)
}

func TestRepeatedPromptStartsFreshSession(t *testing.T) {
	for _, id := range []string{"", "conv"} {
		t.Run("conversation="+id, func(t *testing.T) {
			p, agent := newTestProvider(t)
			req := llmprovider.ChatRequest{ConversationID: id, Messages: []llmprovider.Message{user("repeat")}}
			run := func() <-chan asyncResult[*llmprovider.ChatResponse] {
				return startAsync(func() (*llmprovider.ChatResponse, error) { return p.Chat(t.Context(), req) })
			}
			first := run()
			agent.initialize(t, true, "q", "3.0.0")
			agent.session(t, os.TempDir(), `{"sessionId":"one"}`)
			agent.respond(t, agent.prompt(t, "one", "repeat"), `{"stopReason":"end_turn"}`)
			mustResult(t, first)

			second := run()
			agent.closeSession(t, "one")
			agent.session(t, os.TempDir(), `{"sessionId":"two"}`)
			agent.respond(t, agent.prompt(t, "two", "repeat"), `{"stopReason":"end_turn","usage":{"totalTokens":7}}`)
			if got := mustResult(t, second); got.ConversationID != "two" || got.Usage.TotalTokens != 7 {
				t.Fatalf("repeated prompt = %+v", got)
			}
		})
	}
}

func TestPermissions(t *testing.T) {
	for _, tt := range []struct {
		name, configured, policy, kind, options, choice string
		denied                                          bool
	}{
		{"allow overrides request", "allow", "request", "execute", `{"optionId":"always","kind":"allow_always"},{"optionId":"once","kind":"allow_once"}`, "once", false},
		{"reject overrides bypass", "reject", "bypass", "execute", `{"optionId":"always","kind":"reject_always"},{"optionId":"once","kind":"reject_once"}`, "once", true},
		{"inherit bypass", "inherit", "bypass", "execute", `{"optionId":"fallback","kind":"allow_always"}`, "fallback", false},
		{"auto read", "", "auto-detection", "READ", `{"optionId":"yes","kind":"allow_once"}`, "yes", false},
		{"auto search", "", "auto-detection", "search", `{"optionId":"yes","kind":"allow_once"}`, "yes", false},
		{"auto fetch", "", "auto-detection", "fetch", `{"optionId":"yes","kind":"allow_once"}`, "yes", false},
		{"auto think", "", "auto-detection", "think", `{"optionId":"yes","kind":"allow_once"}`, "yes", false},
		{"auto edit", "", "auto-detection", "edit", `{"optionId":"fallback","kind":"reject_always"}`, "fallback", true},
		{"request without reject option", "", "request", "read", `{"optionId":"yes","kind":"allow_once"}`, "", true},
		{"unknown policy", "", "unknown", "read", `{"optionId":"no","kind":"reject_once"}`, "no", true},
		{"allow is a provider policy", "", "allow", "read", `{"optionId":"no","kind":"reject_once"}`, "no", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			p, agent := newTestProvider(t, WithPermissionPolicy(tt.configured))
			result := startAsync(func() (*llmprovider.ChatResponse, error) {
				return p.Chat(t.Context(), llmprovider.ChatRequest{
					Messages: []llmprovider.Message{user("prompt")}, ACPPermissionPolicy: tt.policy,
				})
			})
			agent.initialize(t, false, "q", "3.0.0")
			agent.session(t, os.TempDir(), `{"sessionId":"s"}`)
			prompt := agent.prompt(t, "s", "prompt")
			agent.send(t, fmt.Sprintf(`{"jsonrpc":"2.0","id":101,"method":"session/request_permission","params":{
				"sessionId":"s","toolCall":{"kind":%q,"title":"Run tool"},"options":[%s]}}`, tt.kind, tt.options))
			reply := agent.next(t, "")
			if string(reply.ID) != "101" {
				t.Fatalf("permission response ID = %s", reply.ID)
			}
			if tt.choice == "" {
				assertJSON(t, reply.Result, `{"outcome":{"outcome":"cancelled"}}`)
			} else {
				assertJSON(t, reply.Result, fmt.Sprintf(`{"outcome":{"outcome":"selected","optionId":%q}}`, tt.choice))
			}
			agent.respond(t, prompt, `{"stopReason":"end_turn"}`)
			response := mustResult(t, result)
			if got := strings.Contains(response.Choices[0].Message.Reasoning, "[ACP permission denied: Run tool]"); got != tt.denied {
				t.Fatalf("reasoning = %q, denied = %v", response.Choices[0].Message.Reasoning, tt.denied)
			}
		})
	}
}

func TestConcurrentPromptsKeepPermissionPoliciesSeparate(t *testing.T) {
	p, agent := newTestProvider(t)
	startChat := func(policy string) <-chan asyncResult[*llmprovider.ChatResponse] {
		return startAsync(func() (*llmprovider.ChatResponse, error) {
			return p.Chat(t.Context(), llmprovider.ChatRequest{
				ConversationID: "same", Messages: []llmprovider.Message{user("begin")},
				ACPPermissionPolicy: policy,
			})
		})
	}
	allow := startChat("bypass")
	agent.initialize(t, false, "q", "3.0.0")
	agent.session(t, os.TempDir(), `{"sessionId":"allow"}`)
	allowPrompt := agent.prompt(t, "allow", "begin")
	reject := startChat("request")
	agent.session(t, os.TempDir(), `{"sessionId":"reject"}`)
	rejectPrompt := agent.prompt(t, "reject", "begin")

	for _, id := range []string{"allow", "reject"} {
		// Send both requests before reading either response. The in-memory
		// transport would stall here if the reader tried to reply inline.
		agent.send(t, fmt.Sprintf(`{"jsonrpc":"2.0","id":%q,"method":"session/request_permission","params":{
			"sessionId":%q,"toolCall":{"kind":"edit","title":"Edit"},
			"options":[{"optionId":"yes","kind":"allow_once"},{"optionId":"no","kind":"reject_once"}]}}`, id, id))
	}
	expected := map[string]string{`"allow"`: "yes", `"reject"`: "no"}
	for range 2 {
		response := agent.next(t, "")
		want, ok := expected[string(response.ID)]
		if !ok {
			t.Fatalf("unexpected permission response ID %s", response.ID)
		}
		assertJSON(t, response.Result, fmt.Sprintf(`{"outcome":{"outcome":"selected","optionId":%q}}`, want))
		delete(expected, string(response.ID))
	}

	agent.respond(t, rejectPrompt, `{"stopReason":"end_turn"}`)
	agent.respond(t, allowPrompt, `{"stopReason":"end_turn"}`)
	if got := mustResult(t, reject); got.ConversationID != "reject" || !strings.Contains(got.Choices[0].Message.Reasoning, "permission denied") {
		t.Fatalf("rejected conversation = %+v", got)
	}
	if got := mustResult(t, allow); got.ConversationID != "allow" || got.Choices[0].Message.Reasoning != "" {
		t.Fatalf("allowed conversation = %+v", got)
	}
}

func TestCancelAndDropSession(t *testing.T) {
	for _, byClose := range []bool{false, true} {
		t.Run(fmt.Sprintf("close=%t", byClose), func(t *testing.T) {
			p, agent := newTestProvider(t, WithPermissionPolicy("allow"))
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			req := llmprovider.ChatRequest{ConversationID: "c", Messages: []llmprovider.Message{user("old")}}
			result := startAsync(func() (llmprovider.Stream, error) { return p.ChatStream(ctx, req) })
			agent.initialize(t, true, "q", "3.0.0")
			agent.session(t, os.TempDir(), `{"sessionId":"old"}`)
			prompt := agent.prompt(t, "old", "old")
			stream := mustResult(t, result)
			if byClose {
				t.Cleanup(func() { _ = stream.Close() })
			}
			closed := startAsync(func() (bool, error) {
				if byClose {
					return true, stream.Close()
				}
				cancel()
				return true, nil
			})
			msg := agent.next(t, "session/cancel")
			if len(msg.ID) != 0 {
				t.Fatalf("cancel must be a notification, got id %s", msg.ID)
			}
			assertJSON(t, msg.Params, `{"sessionId":"old"}`)
			agent.respond(t, prompt, `{"stopReason":"cancelled"}`)
			agent.closeSession(t, "old")
			mustResult(t, closed)
			if _, err := stream.Recv(); !errors.Is(err, context.Canceled) {
				t.Fatalf("Recv error = %v", err)
			}

			next := startAsync(func() (llmprovider.Stream, error) { return p.ChatStream(t.Context(), req) })
			agent.session(t, os.TempDir(), `{"sessionId":"new"}`)
			newPrompt := agent.prompt(t, "new", "old")
			agent.respond(t, newPrompt, `{"stopReason":"end_turn"}`)
			newStream := mustResult(t, next)
			if chunk, err := newStream.Recv(); err != nil || chunk.Choices[0].FinishReason != "stop" {
				t.Fatalf("new prompt completion = %+v, %v", chunk, err)
			}
			_ = newStream.Close()
		})
	}
}

func TestAgentExitRestartsLazily(t *testing.T) {
	client1, agent1 := agentPipe(t)
	client2, agent2 := agentPipe(t)
	var calls atomic.Int32
	p := New(withTransportFactory(func() (transport, error) {
		switch calls.Add(1) {
		case 1:
			return client1, nil
		case 2:
			return client2, nil
		default:
			return nil, errors.New("unexpected additional start")
		}
	}))
	t.Cleanup(func() { _ = p.Close() })
	if calls.Load() != 0 {
		t.Fatal("agent started before first request")
	}
	req := llmprovider.ChatRequest{ConversationID: "id", Messages: []llmprovider.Message{user("hello")}}
	first := startAsync(func() (*llmprovider.ChatResponse, error) { return p.Chat(t.Context(), req) })
	agent1.initialize(t, false, "q", "3.0.0")
	agent1.session(t, os.TempDir(), `{"sessionId":"old"}`)
	agent1.prompt(t, "old", "hello")
	_ = agent1.Close()
	if err := waitResult(t, first).err; !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("first stream error = %v", err)
	}
	second := startAsync(func() (*llmprovider.ChatResponse, error) { return p.Chat(t.Context(), req) })
	agent2.initialize(t, false, "q", "3.0.0")
	agent2.session(t, os.TempDir(), `{"sessionId":"fresh"}`)
	prompt := agent2.prompt(t, "fresh", "hello")
	agent2.respond(t, prompt, `{"stopReason":"end_turn"}`)
	if response := mustResult(t, second); response.ConversationID != "fresh" || calls.Load() != 2 {
		t.Fatalf("got %+v after %d starts", response, calls.Load())
	}
	_ = p.Close()
	if _, err := p.ListModels(t.Context()); !errors.Is(err, errProviderClosed) {
		t.Fatalf("closed provider error = %v", err)
	}
}

func TestInitializeTimeout(t *testing.T) {
	p, agent := newTestProvider(t, WithInitTimeout(200*time.Millisecond))
	result := startAsync(func() ([]llmprovider.Model, error) { return p.ListModels(t.Context()) })
	agent.next(t, "initialize")
	if err := waitResult(t, result).err; !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "initialize") {
		t.Fatalf("timeout error = %v", err)
	}
}

func TestSessionCacheLRU(t *testing.T) {
	c := newConnection(nil)
	for i := range maxCachedSessions {
		id := fmt.Sprint(i)
		c.releaseSession(&session{sessionInfo: sessionInfo{ID: id}, cwd: "cwd", convID: id, sent: []llmprovider.Message{user(id)}}, true)
	}
	old, stale := c.takeSession("cwd", "0", []llmprovider.Message{user("0"), user("next")})
	if old == nil || len(stale) != 0 {
		t.Fatalf("cache lookup = %v, %v", old, stale)
	}
	c.releaseSession(old, true)
	evicted := c.releaseSession(&session{sessionInfo: sessionInfo{ID: "extra"}}, true)
	if evicted != "1" || len(c.idle) != maxCachedSessions {
		t.Fatalf("evicted %q, cache size %d", evicted, len(c.idle))
	}
}

func TestProcessEnvironmentAndStderrTail(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("Q_ACP_PARENT_TEST", "inherited")
	var stderr bytes.Buffer
	p := New(
		WithCommand(executable, "-test.run=^TestACPProcessHelper$"),
		WithEnvironment("Q_ACP_CHILD_TEST=1", "Q_ACP_OVERRIDE_TEST=old", "Q_ACP_OVERRIDE_TEST=new"),
		WithWorkingDirectory(t.TempDir()), WithStderr(&stderr),
	)
	t.Cleanup(func() { _ = p.Close() })
	_, err = p.ListModels(t.Context())
	if err == nil || !strings.Contains(err.Error(), "inherited/new") || strings.Contains(err.Error(), "discard-this") ||
		len(err.Error()) > stderrTailSize+250 {
		t.Fatalf("unexpected process error (length %d): %.200v", len(fmt.Sprint(err)), err)
	}
	if output := stderr.String(); !strings.Contains(output, "discard-this") || !strings.HasSuffix(output, "inherited/new\n") {
		t.Fatalf("stderr was not forwarded (length %d)", len(output))
	}
}

func TestACPProcessHelper(t *testing.T) {
	if os.Getenv("Q_ACP_CHILD_TEST") != "1" {
		return
	}
	_, _ = fmt.Fprintln(os.Stderr, "discard-this"+strings.Repeat("a", stderrTailSize))
	_, _ = fmt.Fprintf(os.Stderr, "%s/%s\n", os.Getenv("Q_ACP_PARENT_TEST"), os.Getenv("Q_ACP_OVERRIDE_TEST"))
	os.Exit(1)
}

func TestInteractivePermissionOnlyOnce(t *testing.T) {
	var req permissionRequest
	if err := json.Unmarshal([]byte(`{"options":[{"kind":"allow_always","optionId":"forever"},{"kind":"reject_once","optionId":"no"},{"kind":"allow_once","optionId":"once"}]}`), &req); err != nil {
		t.Fatal(err)
	}
	allow := false
	s := chatStream{ctx: t.Context(), policy: "request", approve: func(context.Context, string) bool { return allow }}
	if s.selectPermission(req) != "no" {
		t.Fatal("denial ignored")
	}
	allow = true
	if s.selectPermission(req) != "once" {
		t.Fatal("expected one-time grant")
	}
	req.Options = req.Options[:2]
	if s.selectPermission(req) != "no" {
		t.Fatal("persistent permission granted")
	}
}
