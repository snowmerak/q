package q3ui

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"
	llm "github.com/snowmerak/q/v3/pkg/llm"
	"github.com/snowmerak/q/v3/pkg/memory"
	"github.com/snowmerak/q/v3/pkg/task"
)

type step struct {
	Tool, State string
	Exchange    *exchange `json:",omitempty"`
	ExchangeID  string    `json:",omitempty"`
	Details     []detail  `json:",omitempty"`
	Result      string    `json:",omitempty"`
	Loom        string    `json:",omitempty"`
	loomInput   string
}

type detail struct{ Label, Value string }
type exchange struct{ Question, Answer string }

// Task boundaries and their internal summaries never enter the activity list.
func visibleTool(name string) bool {
	return name != "" && name != "task_start" && name != "task_complete"
}

func (s *Server) toolProgress(slot *agentSlot, call llm.ToolCall, phase, result string) {
	if !visibleTool(call.Function.Name) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st := &slot.status
	if phase == "tool" {
		st.Phase = phase
		st.Steps = append(st.Steps, describeCall(call, "running"))
		return
	}
	// Calls run serially. A skipped batch has no preceding start events.
	// Status snapshots may still be encoded after unlocking.
	if n := len(st.Steps); n > 0 && st.Steps[n-1].State == "running" {
		st.Steps = slices.Clone(st.Steps)
		if call.Function.Name == "ask_to_user" {
			st.Steps[n-1] = describeCall(call, phase)
		}
	} else {
		st.Steps = append(st.Steps, describeCall(call, phase))
	}
	last := &st.Steps[len(st.Steps)-1]
	last.finish(phase, result)
	// The UI fetches a live exchange once, separately from the status poll.
	if last.Exchange != nil && slot.active != nil {
		if slot.active.exchanges == nil {
			slot.active.exchanges = make(map[string]exchange)
		}
		last.ExchangeID = uuid.NewString()
		slot.active.exchanges[last.ExchangeID] = *last.Exchange
		last.Exchange = nil
	}
}

// Project only known fields. Never forward entire argument objects, file
// bodies, browser inputs, memory values, MCP payloads or raw tool output.
var sensitiveValue = regexp.MustCompile(`(?i)authorization|bearer\s|cookie|pass(word|wd|phrase)\b|secret|token\b|api[-_ ]?key|private[-_ ]?key|` +
	`--(auth|user|header|pass)\b|(?:^|\s)-[uHp]\s|://[^/\s]+@|[?&]\w+=|\b(?:sk-|gh[pousr]_|github_pat_)[\w-]+|-----BEGIN `)
var anchor = regexp.MustCompile(`^\d+#[A-Z0-9]{2}`)
var loomID = regexp.MustCompile(`^[0-9a-f]{32}$`)
var spillHeader = regexp.MustCompile(`^Output exceeded inline limit \(\d+ bytes\) and was stored as Loom artifact loom://([0-9a-f]{32})\.\n`)

func describeCall(call llm.ToolCall, state string) step {
	st := step{Tool: call.Function.Name, State: state}
	var args map[string]json.RawMessage
	if strings.HasPrefix(st.Tool, "mcp_") || json.Unmarshal([]byte(call.Function.Arguments), &args) != nil {
		return st
	}
	add := func(label, key string) {
		raw := args[key]
		if len(raw) == 0 {
			return
		}
		var value string
		switch raw[0] {
		case '"':
			if json.Unmarshal(raw, &value) != nil {
				return
			}
			value = strings.TrimSpace(value)
			if strings.HasSuffix(key, "_anchor") {
				value = anchor.FindString(value)
			}
		case '[', '{', 'n':
			return
		default:
			value = string(raw)
		}
		if value == "" {
			return
		}
		if sensitiveValue.MatchString(value) {
			value = "민감 정보 숨김"
		} else if shortened, cut := memory.TruncateRunes(value, 400); cut {
			value = shortened + "…"
		}
		st.Details = append(st.Details, detail{label, value})
	}
	switch st.Tool {
	case "ask_to_user":
		var question string
		if state != "running" && json.Unmarshal(args["question"], &question) == nil && strings.TrimSpace(question) != "" {
			st.Exchange = &exchange{Question: question}
		}
	case "read_file":
		add("경로", "path")
		add("시작 줄", "start_line")
		add("끝 줄", "end_line")
	case "edit_file":
		add("경로", "path")
		add("시작 앵커", "start_anchor")
		add("끝 앵커", "end_anchor")
	case "list_directory", "create_directory", "write_file", "remove_path":
		add("경로", "path")
		add("하위 항목 포함", "recursive")
	case "move_path", "copy_path":
		add("원본", "source")
		add("대상", "destination")
	case "search_files":
		add("검색어", "pattern")
		add("경로", "path")
		add("파일 필터", "glob")
		add("정규식", "regex")
	case "search_archive", "search_skills":
		add("검색어", "query")
		add("종류", "kind")
	case "run_command":
		add("명령", "command")
		add("작업 폴더", "cwd")
		add("제한 시간(ms)", "timeout_ms")
		if string(args["async"]) == "true" {
			st.Details = append(st.Details, detail{"실행 방식", "즉시 백그라운드"})
		}
	case "cmd_status", "wait":
		add("명령 ID", "command_id")
		add("대기 시간(초)", "seconds")
	case "get_archive_context":
		add("자료 ID", "id")
		add("이전 메시지", "before")
		add("이후 메시지", "after")
	case "get_skill", "get_skill_resource", "get_archive_record":
		add("경로", "path")
		add("자료 ID", "id")
	case "loom_inspect", "loom_read", "loom_eval":
		var ref string
		if json.Unmarshal(args["id"], &ref) == nil {
			if id := task.NormalizeLoomID(ref); loomID.MatchString(id) {
				st.loomInput = id
				add("자료 ID", "id")
			}
		}
		add("시작 위치", "offset")
		add("최대 길이", "limit")
	case "memory_set_active_work", "memory_complete_work":
		add("작업 ID", "work_id")
	case "memory_record_fact":
		add("사실 ID", "fact_id")
	case "memory_checkpoint":
		add("기억 버전", "expected_revision")
	case "propose_value":
		add("제안한 원칙", "principle")
	case "remember":
		add("항목", "key")
		add("근거", "basis")
	}
	return st
}

func (st *step) finish(phase, result string) {
	st.State = phase
	if st.Exchange != nil {
		// A clarification is conversational text. Never parse the user's
		// answer as a Loom reference, approval decision or command result.
		if phase == "done" {
			st.Exchange.Answer = result
		}
		return
	}
	// Only link the spill header, never URIs embedded in a file or preview.
	if match := spillHeader.FindStringSubmatch(strings.TrimPrefix(result, "tool failed: ")); match != nil {
		st.Loom = match[1]
	}
	switch {
	case result == "Error: user denied action":
		st.State, st.Result = "failed", "사용자가 승인을 거절했어요."
	case strings.HasPrefix(result, "Batch not executed."):
		st.State, st.Result = "failed", "새 프로젝트 지침을 먼저 확인하기 위해 실행을 보류했어요."
	case strings.HasPrefix(result, "Interrupted;"), strings.HasPrefix(result, "Not executed after interruption."):
		st.State, st.Result = "failed", "작업이 중단됐어요."
	case phase == "failed" || strings.HasPrefix(result, "Error:") || strings.HasPrefix(result, "tool failed:"):
		st.State = "failed"
		switch {
		case st.Tool == "remember" && strings.HasPrefix(result, "Error: unknown memory key"):
			st.Result = "지원하지 않는 기억 항목이에요. 사용자의 작업 선호는 preference에 저장해요."
		case st.Tool == "remember" && strings.HasPrefix(result, "Error: remember.preference is not supported"):
			st.Result = "사용자 발언이 해당 선호를 뒷받침하지 않아 저장하지 않았어요."
		case st.Tool == "remember" && strings.HasPrefix(result, "Error: remember.preference"):
			st.Result = "선호를 검증할 수 없어 저장하지 않았어요."
		case st.Tool == "propose_value":
			st.Result = "현재 작업의 실행 근거와 짧은 원칙이 필요해요."
		case st.Tool == "remember" && strings.HasPrefix(result, "Error: remember.basis"):
			st.Result = "저장 근거는 explicit 또는 inferred여야 해요."
		case st.Tool == "remember" && strings.HasPrefix(result, "Error: remember.quote"):
			st.Result = "이번 사용자 메시지나 추가 답변에서 정확한 인용이 필요해요."
		case st.Tool == "remember" && strings.HasPrefix(result, "Error: remember.value"):
			st.Result = "기억할 내용은 비어 있지 않은 512바이트 이내의 문장이어야 해요."
		case st.Tool == "remember" && strings.HasPrefix(result, "Error: name and address"):
			st.Result = "이름과 호칭은 사용자가 직접 말한 표현이 필요해요."
		case st.Tool == "remember" && strings.HasPrefix(result, "Error: remember "):
			st.Result = "기억 항목, 내용, 사용자 인용과 근거를 확인해야 해요."
		case strings.HasPrefix(result, "Error: invalid LINE#HASH"):
			st.Result = "파일을 읽고 시작 줄과 끝 줄의 앵커를 확인해야 해요."
		case strings.HasPrefix(result, "tool failed: stale "):
			st.Result = "파일이 바뀌어 앵커가 일치하지 않아요."
		case strings.Contains(result, "no such file or directory"), strings.Contains(result, "cannot find the file"), strings.Contains(result, "cannot find the path"):
			st.Result = "파일이나 폴더를 찾지 못했어요."
		case strings.Contains(result, "context canceled"):
			st.Result = "작업이 중단됐어요."
		}
	case st.Tool == "propose_value":
		st.Result = "회고에서 검토할 후보로 기록했어요."
	case st.Tool == "edit_file" && strings.HasPrefix(result, "No content change."):
		st.Result = "기존 내용과 같아 파일을 변경하지 않았어요."
	case st.loomInput != "":
		st.Loom = st.loomInput
	case st.Tool == "run_command" || st.Tool == "cmd_status" || st.Tool == "wait":
		var job struct {
			Status   string
			Done     *bool
			ExitCode int `json:"exit_code"`
		}
		if json.Unmarshal([]byte(result), &job) == nil {
			switch {
			case job.Done != nil && *job.Done:
				st.Result = fmt.Sprintf("종료 코드 %d", job.ExitCode)
			case job.Status == "running" || job.Done != nil:
				st.Result = "백그라운드 실행 중"
			}
		}
	}
}
