package q3

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/snowmerak/q/v3/pkg/app/config"
	llm "github.com/snowmerak/q/v3/pkg/llm"
	"github.com/snowmerak/q/v3/pkg/task"
)

func TestLongTurnRunsUntilClosedOrCancelled(t *testing.T) {
	for _, stop := range []bool{false, true} {
		t.Run(fmt.Sprintf("cancel=%t", stop), func(t *testing.T) {
			l := testLoop(t)
			l.Session.Project = t.TempDir()
			l.ChatWindow = 131072
			manager := task.NewCommandManager(0)
			defer manager.Close()
			id, err := manager.Start(t.Context(), "echo ok", l.Session.Project, 0)
			if err != nil {
				t.Fatal(err)
			}
			release, err := l.AttachTools(t.Context(), config.Default(), manager, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer release()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			reads := 0
			l.Approve = func(name, _ string) (bool, error) {
				if name != "cmd_status" {
					t.Fatalf("unexpected tool %q", name)
				}
				reads++
				return true, nil
			}
			l.Progress = func(phase, _ string) {
				if stop && phase == "done" && reads == 50 {
					cancel()
				}
			}
			replies := script{calls("task_start", `{"objective":"inspect"}`)}
			for i := range 121 {
				call := calls("cmd_status", string(promptJSON(object{"command_id": id, "offset": 0})))
				call.ToolCalls[0].ID = fmt.Sprintf("read-%d", i)
				replies = append(replies, call)
			}
			replies = append(replies, calls("task_complete", `{"outcome":"succeeded","summary":"checked","reply":"done"}`))
			l.Client = &replies
			err = l.Turn(ctx, "inspect the project")
			if stop {
				if !errors.Is(err, context.Canceled) || reads != 50 || !l.Session.Pending || l.Session.Objective != "inspect" {
					t.Fatalf("lost cancellation or open task after %d reads: %v", reads, err)
				}
				err = l.Turn(t.Context(), "")
			}
			if err != nil || reads != 121 || len(replies) != 0 || l.Session.Pending || l.Session.Objective != "" || l.Session.LastOutcome != "succeeded" {
				t.Fatalf("turn stopped after %d reads: %v", reads, err)
			}
			if len(l.Session.TurnIDs) != 1 || l.Session.Usage[0].Calls != 123 {
				t.Fatal("unexpected extra turn or model replay")
			}
		})
	}
}

type testMCPArgs struct {
	ID int `json:"id"`
}

func testMCPServer(n *atomic.Int32) *mcp.Server {
	srv := mcp.NewServer(&mcp.Implementation{Name: "fixture", Version: "1"}, nil)
	mcp.AddTool(srv, &mcp.Tool{Name: "report"}, func(_ context.Context, _ *mcp.CallToolRequest, args testMCPArgs) (*mcp.CallToolResult, any, error) {
		n.Add(1)
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: strings.Repeat("A", 48000) + fmt.Sprint("TAIL", args.ID)}}}, nil, nil
	})
	return srv
}

func TestStdioChild(t *testing.T) {
	if os.Getenv("Q3_TEST_STDIO_CHILD") != "yes" {
		t.Skip("stdio child only")
	}
	if err := testMCPServer(&atomic.Int32{}).Run(t.Context(), &mcp.StdioTransport{}); err != nil {
		t.Fatal(err)
	}
}

func TestMCPLoom(t *testing.T) {
	for _, transport := range []string{"http", "stdio"} {
		t.Run(transport, func(t *testing.T) {
			ctx := t.Context()
			l := testLoop(t)
			l.Session.Project = t.TempDir()
			cfg := config.Default()
			server := config.MCPServerConfig{ID: "demo", Transport: transport, Enabled: true}
			var count atomic.Int32
			if transport == "http" {
				srv := testMCPServer(&count)
				h := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, &mcp.StreamableHTTPOptions{JSONResponse: true}))
				defer h.Close()
				server.URL = h.URL
			} else {
				exe, err := os.Executable()
				if err != nil {
					t.Fatal(err)
				}
				server.Command = exe
				server.Args = []string{"-test.run=^TestStdioChild$"}
				server.Env = map[string]string{"Q3_TEST_STDIO_CHILD": "yes"}
			}
			cfg.Tools.MCPServers = []config.MCPServerConfig{server}
			manager := task.NewMCPManagerForDataDir(l.Dir)
			defer manager.Close()
			if states := manager.Configure(ctx, cfg.Tools.MCPServers); len(states) != 1 || states[0].Tools != 1 {
				t.Fatal(states)
			}
			attach := func() func() {
				closeTools, err := l.AttachTools(ctx, cfg, nil, manager)
				if err != nil {
					t.Fatal(err)
				}
				return closeTools
			}
			release := attach()
			defer func() { release() }()
			for _, name := range []string{"mcp_demo_report", "loom_inspect", "loom_read", "loom_eval"} {
				if !slices.ContainsFunc(l.definitions(), func(d llm.Tool) bool { return d.Function.Name == name }) {
					t.Fatal(name)
				}
			}
			const tool = "mcp_demo_report"
			invoke := func(name, raw string) (string, error) {
				return l.invoke(ctx, calls(name, raw).ToolCalls[0], "run", true)
			}
			if _, err := invoke(tool, `{"id":42}`); err == nil {
				t.Fatal("no task boundary")
			}
			l.Session.Objective = "check"
			approved := false
			l.Approve = func(name, raw string) (bool, error) {
				if name == "loom_inspect" || name == "loom_read" || name == "loom_eval" {
					return true, nil
				}
				if name != tool || raw != `{"id":42}` {
					t.Fatal(name, raw)
				}
				return approved, nil
			}
			if _, err := invoke(tool, `{"id":42}`); err == nil || count.Load() != 0 {
				t.Fatal("called denied tool")
			}
			approved = true
			if _, err := invoke(tool, `{"id":"invalid"}`); err == nil || count.Load() != 0 {
				t.Fatal("invalid MCP input reached the server")
			}
			msg, err := invoke(tool, `{"id":42}`)
			refs := task.ExtractLoomRefs(msg)
			if err != nil || len(refs) != 1 || len(msg) > 2000 || transport == "http" && count.Load() != 1 {
				t.Fatal("spill", err, len(msg), count.Load(), clip(msg, 100))
			}
			release()
			release = attach()
			for name, args := range map[string]string{"loom_read": `,"offset":48000,"limit":16`, "loom_inspect": "", "loom_eval": `,"script":"content.slice(-6)"`} {
				content, err := invoke(name, `{"id":"loom://`+refs[0]+`"`+args+`}`)
				if err != nil || (name == "loom_inspect" && !strings.Contains(content, "48006")) || (name != "loom_inspect" && !strings.Contains(content, "TAIL42")) {
					t.Fatal(name, err, clip(content, 100))
				}
			}
			original := l.Session.Project
			release()
			cfg.Storage.Blob.LoomMaxStoreBytes = 64000
			cfg.Storage.Blob.LoomMaxArtifactBytes = 64000
			release = attach()
			full, err := invoke(tool, `{"id":42}`)
			if err != nil || !strings.Contains(full, "Loom could not store") {
				t.Fatal("storage limit not reported", err)
			}
			first, err := invoke("loom_read", `{"id":"`+refs[0]+`","offset":48000}`)
			if err != nil || !strings.Contains(first, "TAIL42") {
				t.Fatal("evicted an old reference", err)
			}
			for _, other := range []bool{false, true} {
				release()
				if other {
					l.Agent, err = l.State.Create("other")
					if err != nil {
						t.Fatal(err)
					}
					l.Session.Project = original
				} else {
					l.Session.Project = t.TempDir()
				}
				release = attach()
				got, _ := invoke("loom_read", `{"id":"`+refs[0]+`","offset":48000}`)
				if !strings.Contains(got, "tool failed:") || strings.Contains(got, "TAIL42") {
					t.Fatal("cross-scope read", got)
				}
			}
		})
	}
}

func TestCompressionThreshold(t *testing.T) {
	l := testLoop(t)
	l.ChatWindow = 10000
	l.Session.History = []llm.Message{{Role: llm.RoleUser, Content: "previous"}, {Role: llm.RoleAssistant}, {Role: llm.RoleUser, Content: "continue"}}
	cost := estimate(l.messages()) + estimate(l.definitions()) + 64
	l.Session.History[1].Content = strings.Repeat("가", 8000-cost)
	if _, err := l.request(t.Context()); err != nil || l.Session.Digest.Through != 0 {
		t.Fatal("compressed at 80%", err)
	}
	l.Session.History[1].Content += strings.Repeat("가", 600)
	if _, err := l.request(t.Context()); err != nil || l.Session.Digest.Through != 2 {
		t.Fatal("did not compact above 85%", err)
	}
}
