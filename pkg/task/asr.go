package task

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/snowmerak/q/v2/pkg/domain"
)

const maxASRAudioFileBytes int64 = 25 << 20

// TranscribeRequest contains an audio payload to be converted into text.
type TranscribeRequest struct {
	Filename string
	Audio    []byte
	Language string
	Prompt   string
}

// TranscribeResult holds a speech-to-text transcription returned by a Transcriber.
type TranscribeResult struct {
	Text     string  `json:"text"`
	Language string  `json:"language,omitempty"`
	Duration float64 `json:"duration,omitempty"`
	Model    string  `json:"model,omitempty"`
}

// Transcriber converts spoken audio bytes into text.
type Transcriber interface {
	Transcribe(ctx context.Context, req TranscribeRequest) (TranscribeResult, error)
}

func registerASRTool(reg *Registry, fn func() Transcriber) {
	reg.register(ToolSpec{
		Name:        "transcribe_audio",
		Description: "Transcribe a local audio file (wav, mp3, m4a, ogg, flac, webm) to text using the configured ASR transcription service.",
		Source:      domain.ToolSourceBuiltin,
		Risk:        RiskRead,
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path": map[string]any{
					"type":        "string",
					"description": "Path to the local audio file to transcribe.",
				},
				"language": map[string]any{
					"type":        "string",
					"description": "Optional ISO-639-1 language hint, e.g. 'ko' or 'en'.",
				},
				"prompt": map[string]any{
					"type":        "string",
					"description": "Optional context or vocabulary hint for transcription.",
				},
			},
			"required":             []string{"path"},
			"additionalProperties": false,
		},
		Handler: func(ctx context.Context, call CallContext, argsJSON string) (ToolOutput, error) {
			var args struct {
				Path     string `json:"path"`
				Language string `json:"language"`
				Prompt   string `json:"prompt"`
			}
			if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
				return ToolOutput{Content: "invalid transcribe_audio arguments: " + err.Error(), IsError: true}, nil
			}
			if fn == nil {
				return ToolOutput{Content: "ASR transcription is not configured. Enable ASR in Settings first.", IsError: true}, nil
			}
			tr := fn()
			if tr == nil {
				return ToolOutput{Content: "ASR transcription is not configured or currently disabled. Enable ASR in Settings first.", IsError: true}, nil
			}

			guard, err := newPathGuard(call.AllowedRoots, call.DataDir, call.WorkDir)
			if err != nil {
				return ToolOutput{}, err
			}
			resolved, err := guard.resolve(args.Path)
			if err != nil {
				return ToolOutput{Content: err.Error(), IsError: true}, nil
			}

			info, err := os.Stat(resolved)
			if err != nil {
				return ToolOutput{Content: err.Error(), IsError: true}, nil
			}
			if info.IsDir() {
				return ToolOutput{Content: fmt.Sprintf("%q is a directory, not an audio file", args.Path), IsError: true}, nil
			}
			if info.Size() == 0 {
				return ToolOutput{Content: fmt.Sprintf("audio file %q is empty", args.Path), IsError: true}, nil
			}
			if info.Size() > maxASRAudioFileBytes {
				return ToolOutput{Content: fmt.Sprintf("audio file %q exceeds 25 MiB limit (%d bytes)", args.Path, info.Size()), IsError: true}, nil
			}

			audioBytes, err := os.ReadFile(resolved)
			if err != nil {
				return ToolOutput{Content: err.Error(), IsError: true}, nil
			}
			if len(audioBytes) == 0 {
				return ToolOutput{Content: fmt.Sprintf("audio file %q is empty", args.Path), IsError: true}, nil
			}

			res, err := tr.Transcribe(ctx, TranscribeRequest{
				Filename: filepath.Base(resolved),
				Audio:    audioBytes,
				Language: strings.TrimSpace(args.Language),
				Prompt:   strings.TrimSpace(args.Prompt),
			})
			if err != nil {
				return ToolOutput{Content: "ASR transcription failed: " + err.Error(), IsError: true}, nil
			}

			outPayload := struct {
				Path     string  `json:"path"`
				Text     string  `json:"text"`
				Language string  `json:"language,omitempty"`
				Duration float64 `json:"duration,omitempty"`
				Model    string  `json:"model,omitempty"`
			}{
				Path:     resolved,
				Text:     res.Text,
				Language: res.Language,
				Duration: res.Duration,
				Model:    res.Model,
			}
			encoded, err := json.MarshalIndent(outPayload, "", "  ")
			if err != nil {
				return ToolOutput{}, err
			}
			return ToolOutput{Content: string(encoded)}, nil
		},
	})
}
