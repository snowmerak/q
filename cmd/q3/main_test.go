package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/snowmerak/q/v3/internal/q3"
	llm "github.com/snowmerak/q/v3/pkg/llm"
)

func TestCLI(t *testing.T) {
	dir, project := t.TempDir(), t.TempDir()
	t.Setenv("Q3_DATA_DIR", dir)
	t.Setenv("Q3_SEARCH_DRIVER", "")
	t.Setenv("Q3_SEARCH_URL", "")
	var requests []llm.ChatRequest
	call := func(name, args string) llm.Message {
		return llm.Message{ToolCalls: []llm.ToolCall{{ID: name, Type: llm.ToolTypeFunction, Function: llm.FunctionCall{Name: name, Arguments: args}}}}
	}
	read := `{"command":"cat hello.txt"}`
	if runtime.GOOS == "windows" {
		read = `{"command":"Get-Content -LiteralPath hello.txt"}`
	}
	replies := []llm.Message{
		call("remember", `{"key":"name","value":"루나","quote":"넌 루나","basis":"explicit"}`),
		{Content: "안녕"},
		call("response_submit", `{}`),
		call("task_start", `{"objective":"read"}`),
		{Content: "확인할게"},
		call("run_command", read),
		call("run_command", `{"command":"echo changed > hello.txt"}`),
		call("task_complete", `{"outcome":"succeeded","summary":"read","reply":"읽었어"}`),
		{Content: "새 대화"},
		call("response_submit", `{}`),
		{Content: "[]"}, {Content: "[]"},
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/models") {
			_, _ = fmt.Fprint(w, `{"data":[{"id":"test"}]}`)
			return
		}
		var req llm.ChatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
		}
		i := len(requests)
		if i >= len(replies) {
			t.Error("unexpected chat call")
			http.Error(w, "unexpected", 400)
			return
		}
		requests = append(requests, req)
		msg := replies[i]
		msg.Role = llm.RoleAssistant
		if err := json.NewEncoder(w).Encode(llm.ChatResponse{Model: "test", Choices: []llm.Choice{{Message: msg, FinishReason: "stop"}}}); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	cfg := fmt.Sprintf(`{"llm":{"providers":[{"id":"mock","prefix":"mock","enabled":true,"type":"openai-compatible","kind":"openai","base_url":%q,"models":["test"]}],"roles":{"chat_model":"mock/test"}}}`, server.URL+"/v1")
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(cfg), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "hello.txt"), []byte("original-text"), 0600); err != nil {
		t.Fatal(err)
	}
	exec := func(args ...string) string {
		var out bytes.Buffer
		if err := run(t.Context(), args, strings.NewReader("y\nn\n"), &out, io.Discard); err != nil {
			t.Fatalf("%s: %v", args[0], err)
		}
		return out.String()
	}
	exec("new", "hidden-label")
	exec("new", "second-label")
	exec("chat", "-agent", "hidden-label", "넌 루나")
	exec("chat", "-agent", "hidden-label", "-project", project, "파일 읽어줘")
	exec("chat", "-agent", "second-label", "안녕")
	if result := exec("learn", "-agent", "hidden-label"); strings.Count(result, "done calls=1") != 2 {
		t.Fatal(result)
	}
	if result := exec("learn", "-agent", "hidden-label"); !strings.Contains(result, "nothing to review") {
		t.Fatal(result)
	}
	if result := exec("values", "-agent", "hidden-label"); strings.TrimSpace(result) != "[]" {
		t.Fatal(result)
	}
	for _, req := range requests[10:] {
		if len(req.Tools) > 0 || len(req.Messages) != 2 || strings.Contains(req.Messages[1].Content, "original-text") {
			t.Fatal("review exposed tools or raw results")
		}
	}
	b, _ := json.Marshal(requests)
	if bytes.Contains(b, []byte("hidden-label")) || bytes.Contains(b, []byte("second-label")) {
		t.Fatal("alias leaked")
	}
	if len(requests) != len(replies) || !strings.Contains(requests[3].Messages[0].Content, "루나") || strings.Contains(requests[8].Messages[0].Content, "루나") {
		t.Fatal("profile scope")
	}
	if !strings.Contains(requests[6].Messages[len(requests[6].Messages)-1].Content, "original-text") {
		t.Fatal("file read was not returned")
	}
	if !strings.Contains(requests[7].Messages[len(requests[7].Messages)-1].Content, "denied") {
		t.Fatal("write not denied")
	}
	data, err := os.ReadFile(filepath.Join(project, "hello.txt"))
	if err != nil || string(data) != "original-text" {
		t.Fatal("unapproved write")
	}
	state, err := q3.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if s := state.Agents[0].Sessions[1]; s.Pending || s.Objective != "" || s.LastOutcome != "succeeded" {
		t.Fatal("task did not close")
	}
}
