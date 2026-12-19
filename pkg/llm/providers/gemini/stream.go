package gemini

import (
	"bufio"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	llmprovider "github.com/snowmerak/q/v2/pkg/llm"
)

type generationResponse struct {
	ID           string `json:"responseId"`
	ModelVersion string `json:"modelVersion"`
	Candidates   []struct {
		Index        int     `json:"index"`
		Content      content `json:"content"`
		FinishReason string  `json:"finishReason"`
	} `json:"candidates"`
	PromptFeedback *struct {
		BlockReason string `json:"blockReason"`
	} `json:"promptFeedback"`
	Usage *usageMetadata `json:"usageMetadata"`
	Error *APIError      `json:"error"`
}

func (r generationResponse) promptBlockError() *APIError {
	if len(r.Candidates) > 0 || r.PromptFeedback == nil || r.PromptFeedback.BlockReason == "" {
		return nil
	}
	reason := r.PromptFeedback.BlockReason
	return apiError(http.StatusBadRequest, &APIError{
		Code: http.StatusBadRequest, Status: reason, Message: "prompt blocked: " + reason,
	})
}

type usageMetadata struct {
	PromptTokens    *int `json:"promptTokenCount"`
	CandidateTokens *int `json:"candidatesTokenCount"`
	ThoughtTokens   *int `json:"thoughtsTokenCount"`
	TotalTokens     *int `json:"totalTokenCount"`
	CachedTokens    *int `json:"cachedContentTokenCount"`
}

func (u usageMetadata) normalize() llmprovider.Usage {
	output := u.CandidateTokens
	if u.ThoughtTokens != nil {
		output = new(*u.ThoughtTokens)
		if u.CandidateTokens != nil {
			*output += *u.CandidateTokens
		}
	}
	return llmprovider.UsageCounts{
		Input: u.PromptTokens, Output: output, Total: u.TotalTokens, CacheRead: u.CachedTokens, Reasoning: u.ThoughtTokens,
	}.Normalize()
}

type candidateState struct {
	inThought bool
	toolCount int
}

func (s *candidateState) message(provider *Provider, parts []part, finished bool) llmprovider.Message {
	message := llmprovider.Message{Role: llmprovider.RoleAssistant}
	var text strings.Builder
	closeThought := func() {
		if s.inThought {
			text.WriteString("</think>")
			s.inThought = false
		}
	}
	for _, part := range parts {
		if part.Text != nil && *part.Text != "" {
			switch {
			case part.Thought && !s.inThought:
				text.WriteString("<think>")
				s.inThought = true
			case !part.Thought:
				closeThought()
			}
			text.WriteString(*part.Text)
		}
		if part.FunctionCall != nil {
			closeThought()
			message.ToolCalls = append(message.ToolCalls, provider.toolCall(part, s.toolCount))
			s.toolCount++
		}
	}
	if finished {
		closeThought()
	}
	message.Content = text.String()
	return message
}

func finishReason(reason string, hasTools bool) string {
	switch reason {
	case "STOP":
		if hasTools {
			return "tool_calls"
		}
		return "stop"
	case "MAX_TOKENS":
		return "length"
	case "SAFETY", "RECITATION", "IMAGE_SAFETY", "BLOCKLIST", "PROHIBITED_CONTENT", "SPII":
		return "content_filter"
	default:
		return reason
	}
}

type sseStream struct {
	provider *Provider
	body     io.ReadCloser
	reader   *bufio.Reader
	headers  http.Header

	recvMu     sync.Mutex
	closed     atomic.Bool
	closeOnce  sync.Once
	closeErr   error
	id         string
	model      string
	candidates map[int]*candidateState
	sawFinish  bool
	usage      usageMetadata
}

func newSSEStream(provider *Provider, model string, response *http.Response) *sseStream {
	return &sseStream{
		provider: provider, model: model, body: response.Body,
		reader: bufio.NewReader(response.Body), headers: response.Header.Clone(),
		candidates: make(map[int]*candidateState),
	}
}

func (s *sseStream) ResponseHeaders() http.Header { return s.headers.Clone() }

func (s *sseStream) Close() error {
	s.closed.Store(true)
	s.closeOnce.Do(func() { s.closeErr = s.body.Close() })
	return s.closeErr
}

func (s *sseStream) Recv() (*llmprovider.ChatChunk, error) {
	s.recvMu.Lock()
	defer s.recvMu.Unlock()
	if s.closed.Load() {
		return nil, io.EOF
	}
	for {
		data, err := readSSEData(s.reader)
		if data == "[DONE]" {
			return s.finish()
		}
		if errors.Is(err, io.EOF) {
			if s.sawFinish {
				return s.finish()
			}
			_ = s.Close()
			return nil, io.ErrUnexpectedEOF
		}
		if err != nil {
			_ = s.Close()
			return nil, fmt.Errorf("gemini: read stream: %w", err)
		}
		var response generationResponse
		if err := json.Unmarshal([]byte(data), &response); err != nil {
			_ = s.Close()
			return nil, fmt.Errorf("gemini: decode stream: %w", err)
		}
		if response.Error != nil {
			_ = s.Close()
			status := response.Error.Code
			if status < 400 || status >= 600 {
				status = http.StatusBadGateway
			}
			return nil, apiError(status, response.Error)
		}
		if err := response.promptBlockError(); err != nil {
			_ = s.Close()
			return nil, err
		}
		if response.ID != "" {
			s.id = response.ID
		}
		if response.ModelVersion != "" {
			s.model = response.ModelVersion
		}
		chunk := s.chunk()
		if response.Usage != nil {
			// Candidate and thought counts can arrive in separate snapshots.
			next := response.Usage
			s.usage = usageMetadata{
				PromptTokens:    cmp.Or(next.PromptTokens, s.usage.PromptTokens),
				CandidateTokens: cmp.Or(next.CandidateTokens, s.usage.CandidateTokens),
				ThoughtTokens:   cmp.Or(next.ThoughtTokens, s.usage.ThoughtTokens),
				CachedTokens:    cmp.Or(next.CachedTokens, s.usage.CachedTokens),
				TotalTokens:     next.TotalTokens,
			}
			usage := s.usage.normalize()
			chunk.Usage = usage.OrNil()
		}
		for _, candidate := range response.Candidates {
			if candidate.FinishReason != "" {
				s.sawFinish = true
			}
			state := s.candidates[candidate.Index]
			if state == nil {
				state = &candidateState{}
				s.candidates[candidate.Index] = state
			}
			delta := state.message(s.provider, candidate.Content.Parts, candidate.FinishReason != "")
			reason := finishReason(candidate.FinishReason, state.toolCount > 0)
			if delta.Content != "" || len(delta.ToolCalls) != 0 || reason != "" {
				chunk.Choices = append(chunk.Choices, llmprovider.Choice{
					Index: candidate.Index, Delta: &delta, FinishReason: reason,
				})
			}
		}
		if len(chunk.Choices) > 0 || chunk.Usage != nil {
			return chunk, nil
		}
	}
}

func (s *sseStream) chunk() *llmprovider.ChatChunk {
	return &llmprovider.ChatChunk{
		ID: s.id, Model: s.model, Object: "chat.completion.chunk", Choices: make([]llmprovider.Choice, 0),
	}
}

func (s *sseStream) finish() (*llmprovider.ChatChunk, error) {
	_ = s.Close()
	chunk := s.chunk()
	for _, index := range slices.Sorted(maps.Keys(s.candidates)) {
		if state := s.candidates[index]; state.inThought {
			delta := state.message(s.provider, nil, true)
			chunk.Choices = append(chunk.Choices, llmprovider.Choice{Index: index, Delta: &delta})
		}
	}
	if len(chunk.Choices) == 0 {
		return nil, io.EOF
	}
	return chunk, nil
}

func readSSEData(reader *bufio.Reader) (string, error) {
	var lines []string
	for {
		line, err := reader.ReadString('\n')
		line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		if data, ok := strings.CutPrefix(line, "data:"); ok {
			lines = append(lines, strings.TrimPrefix(data, " "))
		}
		if err != nil && !errors.Is(err, io.EOF) {
			return "", err
		}
		if line == "" || errors.Is(err, io.EOF) {
			if data := strings.TrimSpace(strings.Join(lines, "\n")); data != "" {
				return data, nil
			}
			if err != nil {
				return "", err
			}
			lines = nil
		}
	}
}

var (
	_ llmprovider.Stream           = (*sseStream)(nil)
	_ llmprovider.ResponseHeaderer = (*sseStream)(nil)
)
