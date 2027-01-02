package gemini

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	llmprovider "github.com/snowmerak/q/v3/pkg/llm"
)

const defaultSafetyJSON = `[
	{"category":"HARM_CATEGORY_HARASSMENT","threshold":"OFF"},
	{"category":"HARM_CATEGORY_HATE_SPEECH","threshold":"OFF"},
	{"category":"HARM_CATEGORY_SEXUALLY_EXPLICIT","threshold":"OFF"},
	{"category":"HARM_CATEGORY_DANGEROUS_CONTENT","threshold":"OFF"}
]`

func testProvider(t *testing.T, handler http.HandlerFunc, options ...Option) *Provider {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return New(append([]Option{WithBaseURL(server.URL + "/v1beta/"), WithAPIKey("test-key"), WithHTTPClient(server.Client())}, options...)...)
}

func checkJSON(t *testing.T, label string, actual []byte, expected string) {
	t.Helper()
	var got, want any
	if json.Unmarshal(actual, &got) != nil || json.Unmarshal([]byte(expected), &want) != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%s = %s, want %s", label, actual, expected)
	}
}

func TestChatWireAndToolContinuation(t *testing.T) {
	var requests atomic.Int32
	p := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.RequestURI() != "/v1beta/models/gemini-2.5-flash:generateContent" {
			t.Errorf("request = %s %s", r.Method, r.URL)
		}
		for key, want := range map[string]string{
			"X-Goog-Api-Key": "test-key", "Authorization": "", "Accept": "application/json",
			"Content-Type": "application/json", "X-Custom": "request", "X-Default": "provider",
		} {
			if got := r.Header.Get(key); got != want {
				t.Errorf("%s = %q, want %q", key, got, want)
			}
		}
		var body map[string]json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			http.Error(w, "invalid JSON", http.StatusBadRequest)
			return
		}
		checkJSON(t, "safetySettings", body["safetySettings"], defaultSafetyJSON)
		for _, key := range []string{"reasoning", "stream_options", "prompt_cache_key", "prompt_cache_retention", "safety_identifier"} {
			if _, ok := body[key]; ok {
				t.Errorf("non-native field %q reached upstream", key)
			}
		}
		w.Header().Set("Request-Id", "test-request")
		if requests.Add(1) == 1 {
			checkJSON(t, "systemInstruction", body["systemInstruction"], `{"parts":[{"text":"System\n\nDeveloper"}]}`)
			checkJSON(t, "contents", body["contents"], `[{"role":"user","parts":[{"text":"Describe this"},{"text":" accurately"},{"inlineData":{"mimeType":"image/png","data":"YWJj"}}]}]`)
			checkJSON(t, "generationConfig", body["generationConfig"], `{"candidateCount":1,"temperature":0,"topP":0.5,"maxOutputTokens":22,"stopSequences":["done"],"thinkingConfig":{"thinkingBudget":1536,"includeThoughts":true}}`)
			checkJSON(t, "toolConfig", body["toolConfig"], `{"functionCallingConfig":{"mode":"ANY","allowedFunctionNames":["lookup"]}}`)
			checkJSON(t, "cachedContent", body["cachedContent"], `"cachedContents/context"`)
			checkJSON(t, "tools", body["tools"], `[{"functionDeclarations":[{"name":"lookup","description":"Look up a record","parameters":{"type":"object","properties":{"additionalProperties":{"type":"string"},"value":{"anyOf":[{"type":"object"}]},"optional":{"type":"string","nullable":true},"list":{"type":"array","items":{"type":"integer","nullable":true}},"union":{"anyOf":[{"type":"string"},{"type":"integer"},{"type":"null"}]}}}}]}]`)
			_, _ = io.WriteString(w, `{"responseId":"response-1","modelVersion":"gemini-2.5-flash-v2","candidates":[
				{"index":0,"content":{"parts":[{"text":"one","thought":true,"thoughtSignature":"secret-text"},{"text":" two","thought":true},{"text":"answer"},{"functionCall":{"name":"lookup","args":{"id":123}},"thoughtSignature":"keep-this"},{"functionCall":{"name":"status"}}]},"finishReason":"STOP"},
				{"index":1,"content":{"parts":[{"text":"incomplete","thought":true}]},"finishReason":"MAX_TOKENS"},
				{"index":2,"finishReason":"RECITATION"}],"usageMetadata":{"promptTokenCount":20,"candidatesTokenCount":5,"thoughtsTokenCount":8,"totalTokenCount":33,"cachedContentTokenCount":10}}`)
			return
		}
		checkJSON(t, "continuation contents", body["contents"], `[
			{"role":"user","parts":[{"text":"Describe this"}]},
			{"role":"model","parts":[{"text":"answer"},{"functionCall":{"name":"lookup","args":{"id":123}},"thoughtSignature":"keep-this"},{"functionCall":{"name":"status","args":{}}}]},
			{"role":"user","parts":[{"functionResponse":{"name":"lookup","response":{"found":true}}},{"functionResponse":{"name":"status","response":{"result":"[1,2]"}}}]}
		]`)
		_, _ = io.WriteString(w, `{"candidates":[{"content":{"parts":[{"text":"done"}]},"finishReason":"STOP"}]}`)
	}, WithHeader("X-Custom", "provider"), WithHeader("X-Default", "provider"), WithHeader("Authorization", "ignored"),
		WithBodyField("generationConfig", map[string]any{"candidateCount": 1}),
		WithBodyField("prompt_cache_retention", "24h"))
	request := llmprovider.ChatRequest{
		Model: "models/gemini-2.5-flash",
		Messages: []llmprovider.Message{
			{Role: llmprovider.RoleSystem, Content: "System"},
			{Role: llmprovider.RoleDeveloper, Content: "Developer"},
			{Role: llmprovider.RoleUser, Content: "Describe this"},
			{Role: llmprovider.RoleUser, ContentParts: []llmprovider.MessageContentPart{
				{"type": "input_text", "text": " accurately"},
				{"type": "image_url", "image_url": map[string]any{"url": "data:image/png;base64,YWJj"}},
			}},
		},
		Temperature: new(0.0), TopP: new(0.5), MaxTokens: new(99), MaxCompletionTokens: new(22), Stop: []string{"done"},
		ReasoningEffort: "high",
		Extra: map[string]any{
			"stream_options": map[string]any{"include_usage": true}, "reasoning": map[string]any{"max_tokens": float64(1536)},
			"prompt_cache_key": "openai-cache", "safety_identifier": "openai-safety", "cachedContent": "cachedContents/context",
		},
		Headers:    http.Header{"x-custom": {"request"}, "X-gOog-aPi-kEy": {"ignored"}, "authorization": {"ignored"}, "accept": {"ignored"}, "content-type": {"ignored"}},
		ToolChoice: llmprovider.NamedToolChoice("lookup"),
		Tools: []llmprovider.Tool{{Type: llmprovider.ToolTypeFunction, Function: llmprovider.FunctionDefinition{
			Name: "lookup", Description: "Look up a record", Parameters: map[string]any{
				"type": "object", "$schema": "ignored", "additionalProperties": false,
				"properties": map[string]any{
					"additionalProperties": map[string]any{"type": "string"},
					"value":                map[string]any{"anyOf": []map[string]any{{"type": "object", "additionalProperties": false, "$schema": "ignored"}}},
					"optional":             map[string]any{"type": []string{"string", "null"}},
					"list":                 map[string]any{"type": "array", "items": map[string]any{"type": []any{"null", "integer"}}},
					"union":                map[string]any{"type": []any{"string", "integer", "null"}},
				},
			},
		}}},
	}
	response, err := p.Chat(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	if response.ID != "response-1" || response.Model != "gemini-2.5-flash-v2" || response.Object != "chat.completion" || response.Headers.Get("Request-Id") != "test-request" || len(response.Choices) != 3 {
		t.Fatalf("response metadata = %#v", response)
	}
	first := response.Choices[0]
	if first.Message.Role != llmprovider.RoleAssistant || first.Message.Content != "<think>one two</think>answer" || first.FinishReason != "tool_calls" {
		t.Fatalf("first choice = %#v", first)
	}
	calls := first.Message.ToolCalls
	if len(calls) != 2 || calls[0].Type != llmprovider.ToolTypeFunction || !strings.HasPrefix(calls[0].ID, "call_") || calls[0].ID == calls[1].ID || calls[0].Function.Arguments != `{"id":123}` || calls[1].Function.Arguments != "{}" || calls[1].Index != 1 {
		t.Fatalf("tool calls = %#v", calls)
	}
	if response.Choices[1].Index != 1 || response.Choices[1].FinishReason != "length" || response.Choices[1].Message.Content != "<think>incomplete</think>" || response.Choices[2].FinishReason != "content_filter" {
		t.Errorf("other choices = %#v", response.Choices[1:])
	}
	usage := response.Usage
	if usage.PromptTokens != 20 || usage.CompletionTokens != 13 || usage.TotalTokens != 33 || usage.PromptDetails == nil || usage.PromptDetails.CachedTokens != 10 ||
		usage.CompletionDetails == nil || usage.CompletionDetails.ReasoningTokens != 8 {
		t.Errorf("usage = %#v", usage)
	}
	response, err = p.Chat(t.Context(), llmprovider.ChatRequest{
		Model: "gemini-2.5-flash", Headers: request.Headers, Messages: []llmprovider.Message{
			request.Messages[2],
			{Role: llmprovider.RoleAssistant, Content: "answer"},
			{Role: llmprovider.RoleAssistant, ToolCalls: calls},
			{Role: llmprovider.RoleTool, ToolCallID: calls[0].ID, Content: `{"found":true}`},
			{Role: llmprovider.RoleTool, Name: "status", Content: "[1,2]"},
		},
	})
	if err != nil || len(response.Choices) != 1 || response.Choices[0].FinishReason != "stop" || response.Model != "gemini-2.5-flash" {
		t.Fatalf("continuation response = %#v, err = %v", response, err)
	}
}

func TestToolContinuationPreservesIDsAndOrder(t *testing.T) {
	const parallelHistory = `{"role":"user","parts":[{"text":"compare"}]},
		{"role":"model","parts":[{"functionCall":{"id":"call_native-first","name":"lookup","args":{"slot":1}},"thoughtSignature":"first-signature"},{"functionCall":{"id":"native-second","name":"lookup","args":{"slot":2}}}]},
		{"role":"user","parts":[{"functionResponse":{"id":"call_native-first","name":"lookup","response":{"result":"first"}}},{"functionResponse":{"id":"native-second","name":"lookup","response":{"result":"second"}}}]}`
	var requests atomic.Int32
	p := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			http.Error(w, "invalid JSON", http.StatusBadRequest)
			return
		}
		switch requests.Add(1) {
		case 1:
			_, _ = io.WriteString(w, `{"candidates":[{"content":{"parts":[{"functionCall":{"id":"call_native-first","name":"lookup","args":{"slot":1}},"thoughtSignature":"first-signature"},{"functionCall":{"id":"native-second","name":"lookup","args":{"slot":2}}}]},"finishReason":"STOP"}]}`)
		case 2:
			checkJSON(t, "parallel history", body["contents"], `[`+parallelHistory+`]`)
			_, _ = io.WriteString(w, `{"candidates":[{"content":{"parts":[{"functionCall":{"name":"lookup","args":{"slot":3}},"thoughtSignature":"next-signature"},{"functionCall":{"name":"lookup","args":{"slot":4}}}]},"finishReason":"STOP"}]}`)
		case 3:
			checkJSON(t, "sequential history", body["contents"], `[`+parallelHistory+`,
				{"role":"model","parts":[{"functionCall":{"name":"lookup","args":{"slot":3}},"thoughtSignature":"next-signature"},{"functionCall":{"name":"lookup","args":{"slot":4}}}]},
				{"role":"user","parts":[{"functionResponse":{"name":"lookup","response":{"result":"third"}}},{"functionResponse":{"name":"lookup","response":{"result":"fourth"}}}]}]`)
			_, _ = io.WriteString(w, `{"candidates":[{"content":{"parts":[{"text":"done"}]},"finishReason":"STOP"}]}`)
		default:
			t.Error("unexpected request")
			http.NotFound(w, r)
		}
	})
	request := llmprovider.ChatRequest{Model: "gemini-3-flash", Messages: []llmprovider.Message{{Role: llmprovider.RoleUser, Content: "compare"}}}
	chat := func() llmprovider.Message {
		t.Helper()
		response, err := p.Chat(t.Context(), request)
		if err != nil || len(response.Choices) != 1 {
			t.Fatalf("Chat = %#v, %v", response, err)
		}
		return response.Choices[0].Message
	}
	first := chat()
	if len(first.ToolCalls) != 2 || first.ToolCalls[0].ID != "call_native-first" || first.ToolCalls[1].ID != "native-second" {
		t.Fatalf("native tool calls = %#v", first.ToolCalls)
	}
	request.Messages = append(request.Messages, first,
		llmprovider.Message{Role: llmprovider.RoleTool, ToolCallID: first.ToolCalls[1].ID, Content: "second"},
		llmprovider.Message{Role: llmprovider.RoleTool, ToolCallID: first.ToolCalls[0].ID, Name: "mismatched-name", Content: "first"},
	)
	second := chat()
	if len(second.ToolCalls) != 2 || !strings.HasPrefix(second.ToolCalls[0].ID, "call_") || !strings.HasPrefix(second.ToolCalls[1].ID, "call_") || second.ToolCalls[0].ID == second.ToolCalls[1].ID {
		t.Fatalf("synthetic tool calls = %#v", second.ToolCalls)
	}
	request.Messages = append(request.Messages, second,
		llmprovider.Message{Role: llmprovider.RoleTool, ToolCallID: second.ToolCalls[1].ID, Content: "fourth"},
		llmprovider.Message{Role: llmprovider.RoleTool, ToolCallID: second.ToolCalls[0].ID, Content: "third"},
	)
	if final := chat(); final.Content != "done" {
		t.Fatalf("final message = %#v", final)
	}
}

func TestSafetySettingsPrecedence(t *testing.T) {
	category := "HARM_CATEGORY_HARASSMENT"
	option := WithSafetySettings([]SafetySetting{{Category: category, Threshold: "BLOCK_ONLY_HIGH"}})
	body := WithBodyField("safetySettings", []SafetySetting{{Category: category, Threshold: "BLOCK_MEDIUM_AND_ABOVE"}})
	for _, test := range []struct {
		name    string
		options []Option
		extra   map[string]any
		want    string
	}{
		{name: "option", options: []Option{option}, want: `[{"category":"HARM_CATEGORY_HARASSMENT","threshold":"BLOCK_ONLY_HIGH"}]`},
		{name: "body", options: []Option{option, body}, want: `[{"category":"HARM_CATEGORY_HARASSMENT","threshold":"BLOCK_MEDIUM_AND_ABOVE"}]`},
		{name: "request", options: []Option{option, body}, extra: map[string]any{"safetySettings": []SafetySetting{{Category: category, Threshold: "BLOCK_LOW_AND_ABOVE"}}}, want: `[{"category":"HARM_CATEGORY_HARASSMENT","threshold":"BLOCK_LOW_AND_ABOVE"}]`},
		{name: "empty list", options: []Option{WithSafetySettings(nil)}, want: `[]`},
	} {
		t.Run(test.name, func(t *testing.T) {
			p := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
				var body map[string]json.RawMessage
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				checkJSON(t, "safetySettings", body["safetySettings"], test.want)
				_, _ = io.WriteString(w, `{}`)
			}, test.options...)
			if _, err := p.Chat(t.Context(), llmprovider.ChatRequest{Model: "model", Messages: []llmprovider.Message{{Role: llmprovider.RoleUser, Content: "test"}}, Extra: test.extra}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestReasoningConfig(t *testing.T) {
	for _, test := range []struct {
		model, effort string
		extra         any
		want          string
	}{
		{model: "gemini-2.5-flash", want: `null`},
		{model: "gemini-2.5-flash", effort: "none", want: `{"includeThoughts":false,"thinkingBudget":0}`},
		{model: "gemini-2.5-flash", effort: "off", want: `{"includeThoughts":false,"thinkingBudget":0}`},
		{model: "gemini-2.5-flash", effort: "minimal", want: `{"includeThoughts":true,"thinkingBudget":512}`},
		{model: "gemini-2.5-flash", effort: "low", want: `{"includeThoughts":true,"thinkingBudget":1024}`},
		{model: "gemini-2.5-flash", effort: "medium", want: `{"includeThoughts":true,"thinkingBudget":8192}`},
		{model: "gemini-2.5-flash", extra: map[string]any{"effort": "high"}, want: `{"includeThoughts":true,"thinkingBudget":24576}`},
		{model: "gemini-2.5-flash", effort: "xhigh", want: `{"includeThoughts":true,"thinkingBudget":24576}`},
		{model: "gemini-2.5-flash", effort: "max", want: `{"includeThoughts":true,"thinkingBudget":24576}`},
		{model: "gemini-2.5-flash", extra: map[string]any{"max_tokens": 50000}, want: `{"includeThoughts":true,"thinkingBudget":24576}`},
		{model: "gemini-2.5-flash", extra: map[string]any{"max_tokens": -2}, want: `{"includeThoughts":false,"thinkingBudget":0}`},
		{model: "gemini-2.5-flash", effort: "high", extra: map[string]any{"enabled": false, "max_tokens": 1600}, want: `{"includeThoughts":false,"thinkingBudget":0}`},
		{model: "gemini-2.5-pro", effort: "off", want: `{"includeThoughts":false,"thinkingBudget":128}`},
		{model: "gemini-2.5-pro", effort: "none", extra: map[string]any{"max_tokens": 512}, want: `{"includeThoughts":false,"thinkingBudget":128}`},
		{model: "gemini-2.5-pro", extra: map[string]any{"enabled": false}, want: `{"includeThoughts":false,"thinkingBudget":128}`},
		{model: "gemini-2.5-pro", extra: map[string]any{"max_tokens": 17}, want: `{"includeThoughts":true,"thinkingBudget":128}`},
		{model: "gemini-2.5-pro", extra: map[string]any{"max_tokens": 50000}, want: `{"includeThoughts":true,"thinkingBudget":32768}`},
		{model: "gemini-3-flash", effort: "medium", extra: map[string]any{"effort": "high", "max_tokens": 4096}, want: `{"includeThoughts":true,"thinkingLevel":"MEDIUM"}`},
		{model: "gemini-3-flash", extra: map[string]any{"enabled": false}, want: `{"includeThoughts":false,"thinkingLevel":"MINIMAL"}`},
		{model: "gemini-3-flash", extra: map[string]any{"effort": "low"}, want: `{"includeThoughts":true,"thinkingLevel":"LOW"}`},
		{model: "gemini-3-pro-preview", effort: "minimal", want: `{"includeThoughts":true,"thinkingLevel":"LOW"}`},
		{model: "gemini-3-pro-preview", effort: "medium", want: `{"includeThoughts":true,"thinkingLevel":"HIGH"}`},
		{model: "gemini-3-pro-preview", effort: "xhigh", want: `{"includeThoughts":true,"thinkingLevel":"HIGH"}`},
		{model: "gemini-3-pro-preview", effort: "max", want: `{"includeThoughts":true,"thinkingLevel":"HIGH"}`},
		{model: "gemini-3-pro-preview", effort: "none", want: `{"includeThoughts":false,"thinkingLevel":"LOW"}`},
		{model: "gemini-3-pro-preview", extra: map[string]any{"enabled": false, "max_tokens": 1000}, want: `{"includeThoughts":false,"thinkingLevel":"LOW"}`},
	} {
		actual, err := thinkingConfig(test.model, test.effort, test.extra)
		if err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(actual)
		if err != nil {
			t.Fatal(err)
		}
		checkJSON(t, fmt.Sprintf("%s effort %q extra %v", test.model, test.effort, test.extra), data, test.want)
	}
}

func TestListModelsReasoningProfiles(t *testing.T) {
	p := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"models":[
			{"name":"models/gemini-3-pro-preview","supportedGenerationMethods":["generateContent"],"thinking":true},
			{"name":"models/gemini-3-flash-preview","supportedGenerationMethods":["generateContent"],"thinking":true},
			{"name":"models/gemini-2.5-pro","supportedGenerationMethods":["generateContent"],"thinking":true},
			{"name":"models/gemini-2.5-flash","supportedGenerationMethods":["generateContent"],"thinking":true}
		]}`)
	})
	models, err := p.ListModels(t.Context())
	if err != nil || len(models) != 4 {
		t.Fatalf("ListModels = %v, %v", models, err)
	}
	for index, want := range []struct {
		id, defaultEffort string
		efforts           []string
		maxTokens         bool
		mandatory         bool
	}{
		{"gemini-3-pro-preview", "high", []string{"low", "high"}, false, true},
		{"gemini-3-flash-preview", "medium", []string{"minimal", "low", "medium", "high"}, false, true},
		{"gemini-2.5-pro", "medium", []string{"low", "medium", "high", "xhigh"}, true, true},
		{"gemini-2.5-flash", "medium", []string{"none", "minimal", "low", "medium", "high"}, true, false},
	} {
		model := models[index]
		if model.ID != want.id || model.Capabilities == nil || model.Capabilities.Reasoning == nil {
			t.Fatalf("model %d = %#v", index, model)
		}
		got := model.Capabilities.Reasoning
		if !got.Supported || got.Control != llmprovider.ReasoningControlEffort || got.DefaultEffort != want.defaultEffort ||
			!slices.Equal(got.SupportedEfforts, want.efforts) || got.SupportsMaxTokens != want.maxTokens || got.Mandatory != want.mandatory {
			t.Errorf("reasoning for %s = %#v", model.ID, got)
		}
	}
}

func TestToolChoiceModes(t *testing.T) {
	for _, test := range []struct {
		choice any
		want   string
	}{
		{llmprovider.ToolChoiceNone, `{"functionCallingConfig":{"mode":"NONE"}}`},
		{"auto", `{"functionCallingConfig":{"mode":"AUTO"}}`},
		{"required", `{"functionCallingConfig":{"mode":"ANY"}}`},
		{map[string]any{"type": "function", "function": map[string]any{"name": "lookup"}}, `{"functionCallingConfig":{"mode":"ANY","allowedFunctionNames":["lookup"]}}`},
	} {
		payload := make(map[string]any)
		if err := setTools(payload, llmprovider.ChatRequest{ToolChoice: test.choice}); err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(payload["toolConfig"])
		if err != nil {
			t.Fatal(err)
		}
		checkJSON(t, "toolConfig", data, test.want)
	}
}

func TestListModelsAndAuthentication(t *testing.T) {
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("GOOGLE_API_KEY", "fallback")
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count := requests.Add(1)
		wantKey := map[int32]string{1: "fallback", 2: "fallback", 3: "primary", 4: "primary", 5: "explicit", 6: "explicit"}[count]
		if r.Method != http.MethodGet || r.URL.Path != "/models" || r.URL.Query().Get("pageSize") != "1000" || r.Header.Get("X-Goog-Api-Key") != wantKey {
			t.Errorf("model list request = %s %s with key %q", r.Method, r.URL, r.Header.Get("X-Goog-Api-Key"))
		}
		if count%2 == 1 {
			if r.URL.Query().Get("pageToken") != "" {
				t.Error("initial request has a page token")
			}
			_, _ = io.WriteString(w, `{"models":[{"name":"models/chat","supportedGenerationMethods":["generateContent"],"inputTokenLimit":100,"outputTokenLimit":50,"thinking":true},{"name":"models/exclude","supportedGenerationMethods":["countTokens"]}],"nextPageToken":"next+ /=?"}`)
			return
		}
		if r.URL.Query().Get("pageToken") != "next+ /=?" {
			t.Errorf("pageToken = %q", r.URL.Query().Get("pageToken"))
		}
		_, _ = io.WriteString(w, `{"models":[{"name":"models/embed","supportedGenerationMethods":["embedContent"],"inputTokenLimit":25}]}`)
	}))
	defer server.Close()
	options := []Option{WithBaseURL(server.URL), WithHTTPClient(server.Client())}
	for _, p := range []func() *Provider{
		func() *Provider { return New(options...) },
		func() *Provider { t.Setenv("GEMINI_API_KEY", "primary"); return New(options...) },
		func() *Provider { return New(append(options, WithAPIKey("explicit"))...) },
	} {
		models, err := p().ListModels(t.Context())
		if err != nil || len(models) != 2 {
			t.Fatalf("models = %#v, error = %v", models, err)
		}
		if models[0].ID != "chat" || models[0].Object != "model" || models[0].OwnedBy != "google" || models[0].ContextLength != 100 || models[0].MaxOutputTokens != 50 || models[0].Capabilities == nil {
			t.Fatalf("chat model = %#v", models[0])
		}
		reasoning := models[0].Capabilities.Reasoning
		if reasoning == nil || !reasoning.Supported || reasoning.Control != llmprovider.ReasoningControlEffort || reasoning.DefaultEffort != "medium" || !reasoning.SupportsMaxTokens || !slices.Equal(reasoning.SupportedEfforts, []string{"minimal", "low", "medium", "high"}) {
			t.Errorf("reasoning = %#v", reasoning)
		}
		if models[1].ID != "embed" || models[1].ContextLength != 25 || models[1].Capabilities != nil {
			t.Errorf("embedding model = %#v", models[1])
		}
	}
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("GOOGLE_API_KEY", "")
	if _, err := New(options...).ListModels(t.Context()); err == nil || !strings.Contains(err.Error(), "API key is required") || requests.Load() != 6 {
		t.Fatalf("missing key error = %v, request count = %d", err, requests.Load())
	}
}

func TestEmbeddingWire(t *testing.T) {
	p := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		if r.Method != http.MethodPost || r.Header.Get("X-Goog-Api-Key") != "test-key" || r.Header.Get("X-Embed") != "example" {
			t.Errorf("unexpected embedding method or headers: %s %v", r.Method, r.Header)
		}
		w.Header().Set("Request-Id", "embedding-test")
		switch r.URL.Path {
		case "/v1beta/models/embed:embedContent":
			checkJSON(t, "single embedding request", body, `{"content":{"parts":[{"text":""}]},"outputDimensionality":2}`)
			_, _ = io.WriteString(w, `{"embedding":{"values":[0.25,-0.5]}}`)
		case "/v1beta/models/embed:batchEmbedContents":
			checkJSON(t, "batch embedding request", body, `{"requests":[{"model":"models/embed","content":{"parts":[{"text":"first"}]},"outputDimensionality":2},{"model":"models/embed","content":{"parts":[{"text":"second"}]},"outputDimensionality":2}]}`)
			_, _ = io.WriteString(w, `{"embeddings":[{"values":[0.25,-0.5]},{"values":[0.75,1]}]}`)
		default:
			t.Errorf("unexpected embedding path %s", r.URL)
			http.NotFound(w, r)
		}
	})
	for _, test := range []struct {
		input any
		count int
	}{{"", 1}, {[]string{"first", "second"}, 2}, {[]any{"first", "second"}, 2}} {
		response, err := p.Embed(t.Context(), llmprovider.EmbeddingRequest{
			Model: "models/embed", Input: test.input, Dimensions: new(2), Headers: http.Header{"X-Embed": {"example"}},
		})
		if err != nil || len(response.Data) != test.count || response.Model != "embed" || response.Object != "list" || response.Headers.Get("Request-Id") != "embedding-test" {
			t.Fatalf("embedding response = %#v, err = %v", response, err)
		}
		want := [][]float32{{0.25, -0.5}, {0.75, 1}}
		for index, item := range response.Data {
			vector, ok := item.Embedding.([]float32)
			if item.Index != index || item.Object != "embedding" || !ok || !slices.Equal(vector, want[index]) {
				t.Errorf("embedding %d = %#v", index, item)
			}
		}
	}
	for _, input := range []any{[]any{"valid", 42}, []string{}, 42} {
		if _, err := p.Embed(t.Context(), llmprovider.EmbeddingRequest{Model: "embed", Input: input}); err == nil {
			t.Errorf("embedding accepted invalid input %#v", input)
		}
	}
}

func TestChatStreamThoughtsToolCallsAndUsage(t *testing.T) {
	p := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		checkJSON(t, "stream safetySettings", body["safetySettings"], defaultSafetyJSON)
		if r.URL.Path == "/v1beta/models/gemini-3-flash:generateContent" {
			checkJSON(t, "stream tool continuation", body["contents"], `[{"role":"model","parts":[{"functionCall":{"id":"stream-native","name":"lookup","args":{"q":"a"}},"thoughtSignature":"stream-signature"},{"functionCall":{"name":"other","args":{}}}]}]`)
			_, _ = io.WriteString(w, `{}`)
			return
		}
		if r.Method != http.MethodPost || r.URL.RequestURI() != "/v1beta/models/gemini-3-flash:streamGenerateContent?alt=sse" || r.Header.Get("Accept") != "text/event-stream" || r.Header.Get("X-Goog-Api-Key") != "test-key" {
			t.Errorf("stream request = %s %s %v", r.Method, r.URL, r.Header)
		}
		checkJSON(t, "generationConfig", body["generationConfig"], `{"thinkingConfig":{"thinkingLevel":"HIGH","includeThoughts":true}}`)
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Request-Id", "stream-test")
		_, _ = io.WriteString(w, ": keepalive\r\n\r\n"+
			"data: {\"responseId\":\"stream-1\",\"modelVersion\":\"gemini-3-flash-v2\",\r\n"+
			"data: \"candidates\":[{\"content\":{\"parts\":[{\"text\":\"first\",\"thought\":true}]}}]}\r\n\r\n"+
			`data: {"candidates":[{"content":{"parts":[{"thoughtSignature":"hidden"},{"text":" second","thought":true},{"text":"answer"},{"functionCall":{"id":"stream-native","name":"lookup","args":{"q":"a"}},"thoughtSignature":"stream-signature"}]}}]}`+"\n\n"+
			`data: {"candidates":[{"content":{"parts":[{"functionCall":{"name":"other"}}]}},{"index":1,"content":{"parts":[{"thought":true,"text":"trailing"}]}}]}`+"\n\n"+
			`data: {"candidates":[{"finishReason":"STOP"},{"index":2,"finishReason":"SAFETY"}]}`+"\n\n"+
			`data: {"usageMetadata":{"promptTokenCount":10,"candidatesTokenCount":5}}`+"\n\n"+
			`data: {"usageMetadata":{"thoughtsTokenCount":3,"totalTokenCount":18}}`)
	})
	stream, err := p.ChatStream(t.Context(), llmprovider.ChatRequest{
		Model: "models/gemini-3-flash", ReasoningEffort: "high", Messages: []llmprovider.Message{{Role: llmprovider.RoleUser, Content: "test"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	if stream.(llmprovider.ResponseHeaderer).ResponseHeaders().Get("Request-Id") != "stream-test" {
		t.Error("missing stream response header")
	}
	var calls []llmprovider.ToolCall
	var text [3]string
	var finish [3]string
	var usage *llmprovider.Usage
	for {
		chunk, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if chunk.Model != "gemini-3-flash-v2" || chunk.ID != "stream-1" || chunk.Object != "chat.completion.chunk" {
			t.Errorf("chunk metadata = %#v", chunk)
		}
		for _, choice := range chunk.Choices {
			text[choice.Index] += choice.Delta.Content
			calls = append(calls, choice.Delta.ToolCalls...)
			if choice.FinishReason != "" {
				finish[choice.Index] = choice.FinishReason
			}
		}
		if chunk.Usage != nil {
			usage = chunk.Usage
		}
	}
	if text != [3]string{"<think>first second</think>answer", "<think>trailing</think>", ""} || finish != [3]string{"tool_calls", "", "content_filter"} {
		t.Errorf("streamed text = %q, finishes = %q", text, finish)
	}
	if usage == nil || usage.PromptTokens != 10 || usage.CompletionTokens != 8 || usage.TotalTokens != 18 || usage.PromptDetails != nil ||
		usage.CompletionDetails == nil || usage.CompletionDetails.ReasoningTokens != 3 {
		t.Errorf("stream usage = %#v", usage)
	}
	if len(calls) != 2 || calls[0].ID != "stream-native" || !strings.HasPrefix(calls[1].ID, "call_") || calls[0].Index != 0 || calls[1].Index != 1 || calls[0].Type != llmprovider.ToolTypeFunction {
		t.Fatalf("streamed tool calls = %#v", calls)
	}
	if _, err := p.Chat(t.Context(), llmprovider.ChatRequest{Model: "gemini-3-flash", Messages: []llmprovider.Message{{Role: llmprovider.RoleAssistant, ToolCalls: calls}}}); err != nil {
		t.Fatal(err)
	}
}

func TestPromptBlockError(t *testing.T) {
	p := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
		const blocked = `{"promptFeedback":{"blockReason":"PROHIBITED_CONTENT"}}`
		if r.URL.Query().Get("alt") == "sse" {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "data: "+blocked+"\n\n")
			return
		}
		_, _ = io.WriteString(w, blocked)
	})
	assertBlocked := func(err error) {
		t.Helper()
		var failure *APIError
		if !errors.As(err, &failure) || failure.StatusCode != http.StatusBadRequest || failure.Code != http.StatusBadRequest ||
			failure.Status != "PROHIBITED_CONTENT" || failure.Message != "prompt blocked: PROHIBITED_CONTENT" {
			t.Fatalf("prompt block error = %v", err)
		}
	}
	request := llmprovider.ChatRequest{Model: "gemini-3-flash", Messages: []llmprovider.Message{{Role: llmprovider.RoleUser, Content: "test"}}}
	_, err := p.Chat(t.Context(), request)
	assertBlocked(err)
	stream, err := p.ChatStream(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	_, err = stream.Recv()
	assertBlocked(err)
	if _, err := stream.Recv(); !errors.Is(err, io.EOF) {
		t.Fatalf("Recv after prompt block = %v", err)
	}
}

func TestStreamTermination(t *testing.T) {
	const partial = `data: {"candidates":[{"content":{"parts":[{"text":"partial"}]}}]}` + "\n\n"
	for _, test := range []struct {
		name, body string
		wantDelta  bool
		wantErr    error
	}{
		{name: "empty disconnect", wantErr: io.ErrUnexpectedEOF},
		{name: "disconnect after delta", body: partial, wantDelta: true, wantErr: io.ErrUnexpectedEOF},
		{name: "done marker after delta", body: partial + "data: [DONE]\n\n", wantDelta: true, wantErr: io.EOF},
	} {
		t.Run(test.name, func(t *testing.T) {
			p := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, test.body)
			})
			stream, err := p.ChatStream(t.Context(), llmprovider.ChatRequest{Model: "gemini-3-flash", Messages: []llmprovider.Message{{Role: llmprovider.RoleUser, Content: "test"}}})
			if err != nil {
				t.Fatal(err)
			}
			defer stream.Close()
			if test.wantDelta {
				chunk, err := stream.Recv()
				if err != nil || len(chunk.Choices) != 1 || chunk.Choices[0].Delta == nil || chunk.Choices[0].Delta.Content != "partial" {
					t.Fatalf("first Recv = %#v, %v", chunk, err)
				}
			}
			if chunk, err := stream.Recv(); chunk != nil || !errors.Is(err, test.wantErr) {
				t.Fatalf("terminal Recv = %#v, %v, want %v", chunk, err, test.wantErr)
			}
			if _, err := stream.Recv(); !errors.Is(err, io.EOF) {
				t.Fatalf("Recv after termination = %v", err)
			}
		})
	}
}

func TestContentFilterFinishReasons(t *testing.T) {
	for _, reason := range []string{"IMAGE_SAFETY", "BLOCKLIST", "PROHIBITED_CONTENT", "SPII"} {
		if got := finishReason(reason, false); got != "content_filter" {
			t.Errorf("finishReason(%q) = %q", reason, got)
		}
	}
}

func TestSignatureCacheEvictsOldest(t *testing.T) {
	p := New()
	signed := part{FunctionCall: &functionCall{Name: "lookup"}, ThoughtSignature: "signature"}
	oldest := p.toolCall(signed, 0).ID
	second := p.toolCall(signed, 0).ID
	for range signatureCacheSize - 2 {
		p.toolCall(signed, 0)
	}
	if p.cachedToolCall(oldest).thoughtSignature == "" {
		t.Fatal("oldest signature was evicted before reaching capacity")
	}
	p.toolCall(part{FunctionCall: &functionCall{Name: "unsigned"}}, 0)
	if p.cachedToolCall(oldest).thoughtSignature == "" {
		t.Fatal("unsigned tool call evicted a signature")
	}
	latest := p.toolCall(signed, 0).ID
	if len(p.toolCallMetadata) != signatureCacheSize || p.cachedToolCall(oldest).thoughtSignature != "" ||
		p.cachedToolCall(second).thoughtSignature != "signature" || p.cachedToolCall(latest).thoughtSignature != "signature" {
		t.Fatal("signature cache did not evict the oldest insertion")
	}
}

type blockingBody struct {
	ctx     context.Context
	reading chan struct{}
	closed  chan struct{}
}

func (b *blockingBody) Read([]byte) (int, error) {
	close(b.reading)
	select {
	case <-b.closed:
		return 0, io.ErrClosedPipe
	case <-b.ctx.Done():
		return 0, b.ctx.Err()
	}
}

func (b *blockingBody) Close() error {
	close(b.closed)
	return nil
}

func TestChatStreamCloseUnblocksRecv(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	body := &blockingBody{ctx: ctx, reading: make(chan struct{}), closed: make(chan struct{})}
	stream := newSSEStream(New(), "model", &http.Response{Body: body})
	recvDone := make(chan error, 1)
	go func() {
		_, err := stream.Recv()
		recvDone <- err
	}()
	select {
	case <-body.reading:
	case <-ctx.Done():
		t.Fatal("Recv did not start reading")
	}
	if err := stream.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-recvDone:
		if err == nil || ctx.Err() != nil {
			t.Errorf("Recv returned %v with context error %v", err, ctx.Err())
		}
	case <-ctx.Done():
		t.Fatal("Recv did not return after Close")
	}
	if _, err := stream.Recv(); !errors.Is(err, io.EOF) {
		t.Errorf("Recv after Close = %v", err)
	}
}

func TestInvalidChatInputs(t *testing.T) {
	p := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("request reached upstream: %s", r.URL)
		http.Error(w, "unexpected request", http.StatusBadRequest)
	})
	for _, test := range []struct {
		message llmprovider.Message
		want    string
	}{
		{llmprovider.Message{Role: llmprovider.RoleSystem, Content: "System"}, "at least one message with content"},
		{llmprovider.Message{Role: llmprovider.RoleUser, ContentParts: []llmprovider.MessageContentPart{
			{"type": "image_url", "image_url": map[string]string{"url": "https://example.invalid/image.png"}},
		}}, "base64 data URL"},
		{llmprovider.Message{Role: llmprovider.RoleAssistant, ToolCalls: []llmprovider.ToolCall{
			{Function: llmprovider.FunctionCall{Name: "lookup", Arguments: "[]"}},
		}}, "must be a JSON object"},
		{llmprovider.Message{Role: llmprovider.RoleTool, ToolCallID: "unknown", Content: "none"}, "function name missing"},
	} {
		_, err := p.Chat(t.Context(), llmprovider.ChatRequest{Model: "model", Messages: []llmprovider.Message{test.message}})
		if err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("Chat returned %v, want error containing %q", err, test.want)
		}
	}
}

func TestAPIErrors(t *testing.T) {
	p := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1beta/models/model:streamGenerateContent":
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "data: {\"error\":{\"code\":429,\"status\":\"RESOURCE_EXHAUSTED\",\"message\":\"quota exceeded\"}}\n\n")
		case "/v1beta/models/embed:embedContent":
			http.Error(w, "upstream unavailable", http.StatusServiceUnavailable)
		default:
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"error":{"code":429,"status":"RESOURCE_EXHAUSTED","message":"quota exceeded"}}`)
		}
	})
	assertQuotaError := func(err error) {
		t.Helper()
		var failure llmprovider.APIError
		if !errors.As(err, &failure) || failure.HTTPStatusCode() != 429 || failure.APIErrorCode() != 429 || failure.APIErrorType() != "RESOURCE_EXHAUSTED" || failure.APIErrorMessage() != "quota exceeded" {
			t.Errorf("quota error = %#v", err)
		}
	}
	request := llmprovider.ChatRequest{Model: "model", Messages: []llmprovider.Message{{Role: llmprovider.RoleUser, Content: "test"}}}
	_, err := p.Chat(t.Context(), request)
	assertQuotaError(err)
	stream, err := p.ChatStream(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	_, err = stream.Recv()
	assertQuotaError(err)
	if _, err := stream.Recv(); !errors.Is(err, io.EOF) {
		t.Errorf("second Recv after error = %v", err)
	}
	_, err = p.Embed(t.Context(), llmprovider.EmbeddingRequest{Model: "embed", Input: "input"})
	var failure llmprovider.APIError
	if !errors.As(err, &failure) || failure.HTTPStatusCode() != 503 || failure.APIErrorMessage() != "Service Unavailable" {
		t.Errorf("non-JSON HTTP error = %#v", err)
	}
}
func TestInlineMedia(t *testing.T) {
	parts, err := userParts(llmprovider.Message{ContentParts: []llmprovider.MessageContentPart{
		{"type": "text", "text": "sample"},
		{"type": "image_url", "image_url": map[string]any{"url": "data:image/png;base64,AAAA"}},
		{"type": "video_url", "video_url": map[string]any{"url": "data:video/mp4;base64,BBBB"}},
		{"type": "input_audio", "input_audio": map[string]any{"format": "mp3", "data": "CCCC"}},
	}})
	if err != nil || len(parts) != 4 || *parts[0].Text != "sample" {
		t.Fatal(err)
	}
	for i, mime := range []string{"image/png", "video/mp4", "audio/mpeg"} {
		data := parts[i+1].InlineData
		if data == nil || data.MIMEType != mime || data.Data != []string{"AAAA", "BBBB", "CCCC"}[i] {
			t.Fatal(i, data)
		}
	}
}
