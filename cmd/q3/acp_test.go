package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/snowmerak/q/v3/internal/q3"
	llm "github.com/snowmerak/q/v3/pkg/llm"
	"github.com/snowmerak/q/v3/pkg/llm/providers/acp"
)

// Exercise both ends of a real stdio connection, using an isolated profile.
func TestACPStdio(t *testing.T) {
	if os.Getenv("Q3_ACP_CHILD") == "1" {
		if err := run(t.Context(), []string{"acp", "-agent", "test"}, os.Stdin, os.Stdout, os.Stderr); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			_, _ = fmt.Fprint(w, `{"data":[{"id":"mock"}]}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"answer\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer upstream.Close()
	dir, project := t.TempDir(), t.TempDir()
	cfg := fmt.Sprintf(`{"version":3,"llm":{"providers":[{"id":"stub","type":"openai-compatible","enabled":true,"base_url":"%s/v1"}],"roles":{"chat_model":"stub/mock"}}}`, upstream.URL)
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(cfg), 0600); err != nil {
		t.Fatal(err)
	}
	st, err := q3.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = st.Create("test"); err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	p := acp.New(acp.WithCommand(exe, "-test.run=^TestACPStdio$"), acp.WithEnvironment("Q3_ACP_CHILD=1", "Q3_DATA_DIR="+dir), acp.WithStderr(os.Stderr))
	defer func() { _ = p.Close() }()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	req := llm.ChatRequest{WorkingDirectory: project, Messages: []llm.Message{{Role: llm.RoleUser, Content: "hello"}}}
	for _, id := range []string{"q3:a/1", "q3:a/1", "q3:b/2"} {
		req.ConversationID = id
		response, err := p.Chat(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		if got := response.Choices[0].Message.Content; got != "answer" {
			t.Fatalf("reply %q", got)
		}
		req.Messages = append(req.Messages, llm.Message{Role: llm.RoleAssistant, Content: "answer"}, llm.Message{Role: llm.RoleUser, Content: "again"})
	}
	st, err = q3.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	sessions := st.Agents[0].Sessions
	if len(sessions) != 2 || len(sessions[0].History) != 4 || len(sessions[1].History) != 2 {
		t.Fatal("ACP session isolation/reuse", len(sessions))
	}
}
