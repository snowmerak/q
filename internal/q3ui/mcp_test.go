package q3ui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/snowmerak/q/v3/internal/q3"
	"github.com/snowmerak/q/v3/pkg/app/config"
	"github.com/snowmerak/q/v3/pkg/task"
)

func TestMCPSettingsToTurn(t *testing.T) {
	srv := mcp.NewServer(&mcp.Implementation{Name: "fixture", Version: "1"}, nil)
	mcp.AddTool(srv, &mcp.Tool{Name: "report"}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: strings.Repeat("big", 20000)}}}, nil, nil
	})
	h := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, &mcp.StreamableHTTPOptions{JSONResponse: true}))
	defer h.Close()
	s := fixture(t, replies{call("task_start", `{"objective":"report"}`), call("mcp_local_report", "{}"), call("task_complete", `{"outcome":"succeeded","summary":"ok","reply":"done"}`)})
	c := config.Default()
	c.Server.Gateway.Enabled = false
	c.LLM.Roles.ChatModel = "test/chat"
	c.Tools.MCPServers = []config.MCPServerConfig{{ID: "hidden", Transport: "stdio", Env: map[string]string{"KEY": "never-emit-me"}}}
	path := filepath.Join(s.dir, config.FileName)
	if err := config.Save(path, c); err != nil {
		t.Fatal(err)
	}
	cfg, err := q3.LoadConfig(s.dir)
	if err != nil {
		t.Fatal(err)
	}
	s.cfg = cfg
	if err = s.startConfig(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = s.watcher.Close()
		s.retired.Wait()
		s.mcp.Close()
		s.providers.close()
	}()
	load := func() settings {
		var v settings
		b, err := json.Marshal(run(t, s, request{Action: "settings"}))
		if err != nil || strings.Contains(string(b), "never-emit-me") {
			t.Fatal("credential exposed", err)
		}
		if err = json.Unmarshal(b, &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	checkStatus := func(want int) {
		t.Helper()
		for {
			d := run(t, s, request{Action: "mcpStatus"}).(data)
			if d["Busy"] == true {
				time.Sleep(5 * time.Millisecond)
				continue
			}
			if d["Error"] != "" || len(d["Servers"].([]task.MCPStatus)) != want {
				t.Fatal(d)
			}
			if want > 1 && d["Servers"].([]task.MCPStatus)[1].Tools != 1 {
				t.Fatal(d)
			}
			return
		}
	}
	v := load()
	v.MCP = append(v.MCP, config.MCPServerConfig{ID: "local", Transport: "http", Enabled: true, URL: h.URL})
	v.LoomMaxStoreBytes = 512 << 20
	v = run(t, s, request{Action: "configure", Settings: &v}).(settings)
	checkStatus(2)
	stored, err := q3.LoadConfig(s.dir)
	if err != nil || stored.Tools.MCPServers[0].Env["KEY"] != "never-emit-me" || stored.Storage.Blob.LoomMaxStoreBytes != 512<<20 {
		t.Fatal("settings round trip", err)
	}
	run(t, s, request{Action: "mcpAction", Revision: v.Revision, ID: "local", Kind: "reconnect"})
	checkStatus(2)
	id := run(t, s, request{Action: "create", Text: "qa"}).(data)["Agent"].(string)
	run(t, s, request{Action: "send", Agent: id, Text: "report"})
	ask := until(t, s, func(st status) bool { return st.Prompt != nil || !st.Busy }).Prompt
	if ask == nil || ask.Tool != "mcp_local_report" {
		t.Fatal("expected MCP approval", ask)
	}
	run(t, s, request{Action: "answer", Agent: id, Approved: true, ID: ask.ID})
	until(t, s, func(st status) bool { return !st.Busy })
	state, err := q3.Load(s.dir)
	if err != nil {
		t.Fatal(err)
	}
	history := state.Agents[0].Sessions[0].History
	if len(history) < 5 || len(task.ExtractLoomRefs(history[4].Content)) != 1 {
		t.Fatal("no Loom reference")
	}
	summary := run(t, s, request{Action: "loom", Agent: id}).(data)
	if summary["Bytes"].(int64) < 32000 || len(summary["Entries"].([]data)) != 1 {
		t.Fatal(summary)
	}
	artifact := summary["Entries"].([]data)[0]["ID"].(string)
	preview := run(t, s, request{Action: "loom", Agent: id, ID: artifact}).(data)
	if len(preview["Preview"].(string)) != 32768 || preview["More"] != true {
		t.Fatal("preview length")
	}
	other := run(t, s, request{Action: "create", Text: "other"}).(data)["Agent"].(string)
	if run(t, s, request{Action: "loom", Agent: other, ID: artifact}).(data)["Preview"] != nil {
		t.Fatal("cross agent read")
	}
	v = load()
	v.MCP = []config.MCPServerConfig{}
	run(t, s, request{Action: "configure", Settings: &v})
	checkStatus(0)
	if len(s.mcp.Tools()) != 0 {
		t.Fatal("stale MCP tools")
	}
	if _, err := s.handle(t.Context(), request{Action: "mcpAction", Revision: v.Revision, ID: "local", Kind: "reconnect"}); err == nil {
		t.Fatal("stale reconnect")
	}
}
