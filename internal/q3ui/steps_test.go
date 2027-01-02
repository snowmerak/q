package q3ui

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCallDetails(t *testing.T) {
	for _, tt := range []struct {
		tool, args, want string
	}{
		{"edit_file", `{"path":"글.md","start_anchor":"1#ZJ:private","new_content":"private"}`, "1#ZJ"},
		{"write_file", `{"path":"글.md","content":"private"}`, "글.md"},
		{"search_files", `{"pattern":"한글","glob":"*.md","ignored":"private"}`, "한글"},
		{"run_command", `{"command":"go test ./...","env":{"A":"private"}}`, "go test ./..."},
		{"run_command", `{"command":"curl -H 'Authorization: Bearer private'"}`, "민감 정보 숨김"},
		{"remember", `{"key":"name","value":"private","quote":"private"}`, "name"},
		{"browser_run", `{"args":["fill","private"]}`, ""},
		{"mcp_report", `{"path":"private","command":"private"}`, ""},
		{"read_file", `{"path":"private"`, ""},
	} {
		st := describeCall(call(tt.tool, tt.args).ToolCalls[0], "running")
		st.finish("done", "private")
		raw, err := json.Marshal(st)
		if err != nil || strings.Contains(string(raw), "private") || !strings.Contains(string(raw), tt.want) {
			t.Errorf("%s: %s, %v", tt.tool, raw, err)
		}
	}
	long := strings.Repeat("글", 401)
	st := describeCall(call("search_archive", `{"query":"`+long+`"}`).ToolCalls[0], "done")
	if len(st.Details) != 1 || st.Details[0].Value != strings.Repeat("글", 400)+"…" {
		t.Fatal(st)
	}
}

func TestSkippedBatchAndCommandResult(t *testing.T) {
	s := &Server{}
	slot := &agentSlot{}
	c := call("read_file", `{"path":"demo"}`).ToolCalls[0]
	s.toolProgress(slot, c, "failed", "Batch not executed. Review instructions.")
	s.toolProgress(slot, c, "tool", "")
	s.toolProgress(slot, c, "done", "file contents")
	cmd := call("wait", `{"command_id":"1"}`).ToolCalls[0]
	s.toolProgress(slot, cmd, "tool", "")
	s.toolProgress(slot, cmd, "done", `{"done":true,"exit_code":2,"output":"private"}`)
	steps := slot.status.Steps
	if len(steps) != 3 || steps[0].State != "failed" || steps[1].State != "done" || steps[2].Result != "종료 코드 2" {
		t.Fatal(steps)
	}
}

func TestRememberValidationReason(t *testing.T) {
	for _, result := range []string{"Error: unknown memory key", "Error: unknown memory key. private", "Error: remember.quote must be copied verbatim. private", "Error: remember.basis must be one of explicit, inferred"} {
		for _, phase := range []string{"done", "failed"} {
			st := describeCall(call("remember", `{"key":"editing_style","value":"private","quote":"private"}`).ToolCalls[0], "running")
			st.finish(phase, result)
			raw, err := json.Marshal(st)
			if err != nil || st.State != "failed" || st.Result == "" || strings.Contains(string(raw), "private") {
				t.Fatalf("invalid memory feedback: %s, %v", raw, err)
			}
		}
	}
}

func TestCommandLaunchDetails(t *testing.T) {
	st := describeCall(call("run_command", `{"command":"echo hello","async":true}`).ToolCalls[0], "running")
	st.finish("done", `{"status":"running","done":false,"command_id":"job"}`)
	if len(st.Details) != 2 || st.Result != "백그라운드 실행 중" {
		t.Fatal(st)
	}
	st = describeCall(call("run_command", `{"command":"echo hello"}`).ToolCalls[0], "running")
	st.finish("done", `{"status":"completed","done":true,"exit_code":7,"output":"private"}`)
	if st.Result != "종료 코드 7" {
		t.Fatal(st)
	}
}
