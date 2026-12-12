package task_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/snowmerak/q/v2/pkg/domain"
	"github.com/snowmerak/q/v2/pkg/task"
)

type stubTranscriber struct {
	got task.TranscribeRequest
	res task.TranscribeResult
	err error
}

func (s *stubTranscriber) Transcribe(_ context.Context, req task.TranscribeRequest) (task.TranscribeResult, error) {
	s.got = req
	return s.res, s.err
}

func TestTranscribeAudioTool(t *testing.T) {
	base := t.TempDir()
	workspace := filepath.Join(base, "work")
	outside := filepath.Join(base, "outside")
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	audioPath := filepath.Join(workspace, "speech.wav")
	outsideAudio := filepath.Join(outside, "secret.wav")
	if err := os.WriteFile(audioPath, []byte("RIFFmockwav"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outsideAudio, []byte("RIFFoutside"), 0o600); err != nil {
		t.Fatal(err)
	}

	call := task.CallContext{
		AllowedRoots: []string{workspace},
		WorkDir:      workspace,
	}

	// Unconfigured transcriber returns clean error.
	disabledReg := task.NewRegistry(task.RegistryDeps{})
	out, err := disabledReg.Execute(t.Context(), call, "transcribe_audio", `{"path":"speech.wav"}`)
	if err != nil {
		t.Fatalf("Execute disabled: %v", err)
	}
	if !out.IsError || !strings.Contains(out.Content, "not configured") {
		t.Fatalf("expected unconfigured error, got: %+v", out)
	}

	// Valid transcription inside allowed_roots.
	stub := &stubTranscriber{
		res: task.TranscribeResult{
			Text:  "오늘 할 일 정리해줘",
			Model: "Qwen/Qwen3-ASR-1.7B",
		},
	}
	reg := task.NewRegistry(task.RegistryDeps{
		TranscriberFn: func() task.Transcriber { return stub },
	})
	spec, ok := reg.Lookup("transcribe_audio")
	if !ok || spec.Source != domain.ToolSourceBuiltin || spec.Risk != task.RiskRead {
		t.Fatalf("unexpected tool spec: ok=%v spec=%+v", ok, spec)
	}

	out, err = reg.Execute(t.Context(), call, "transcribe_audio", `{"path":"speech.wav","language":"ko"}`)
	if err != nil {
		t.Fatalf("Execute valid: %v", err)
	}
	if out.IsError {
		t.Fatalf("unexpected tool error: %s", out.Content)
	}
	if stub.got.Filename != "speech.wav" || stub.got.Language != "ko" || string(stub.got.Audio) != "RIFFmockwav" {
		t.Fatalf("unexpected transcribe request: %+v", stub.got)
	}
	var payload struct {
		Path  string `json:"path"`
		Text  string `json:"text"`
		Model string `json:"model"`
	}
	if err := json.Unmarshal([]byte(out.Content), &payload); err != nil {
		t.Fatalf("decode tool output: %v (%s)", err, out.Content)
	}
	if payload.Text != "오늘 할 일 정리해줘" || payload.Model != "Qwen/Qwen3-ASR-1.7B" {
		t.Fatalf("unexpected payload: %+v", payload)
	}

	// Escaping allowed_roots must be denied.
	out, err = reg.Execute(t.Context(), call, "transcribe_audio", `{"path":`+mustJSON(t, outsideAudio)+`}`)
	if err != nil {
		t.Fatalf("Execute outside: %v", err)
	}
	if !out.IsError || !strings.Contains(out.Content, "allowed_roots") {
		t.Fatalf("expected allowed_roots rejection, got: %+v", out)
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
