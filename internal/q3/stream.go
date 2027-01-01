package q3

import (
	"context"
	"errors"
	"io"
	"strings"

	"github.com/snowmerak/q/v3/internal/llmstream"
	llm "github.com/snowmerak/q/v3/pkg/llm"
)

type streamClient interface {
	ChatStream(context.Context, llm.ChatRequest) (llm.Stream, error)
}

func (l *Loop) report(phase, value string) {
	if l.Progress != nil {
		l.Progress(phase, value)
	}
}

// Only publish visible text. Function arguments (including task_complete's
// internal summary) and provider reasoning never enter the preview.
func (l *Loop) complete(ctx context.Context, req llm.ChatRequest) (llm.Message, error) {
	l.report("generate", "")
	var msg llm.Message
	client, ok := l.Client.(streamClient)
	if !ok || l.Progress == nil {
		resp, err := l.Client.Chat(ctx, req)
		if err != nil {
			return msg, err
		}
		if resp == nil || len(resp.Choices) == 0 {
			return msg, errors.New("model returned no choices; turn paused")
		}
		return resp.Choices[0].Message, ctx.Err()
	}
	stream, err := client.ChatStream(ctx, req)
	if err != nil {
		return msg, err
	}
	defer func() { _ = stream.Close() }()
	parser := llmstream.NewParser()
	var text strings.Builder
	calls := make(map[int]*llm.ToolCall)
	finish := ""
	for {
		chunk, err := stream.Recv()
		if ctx.Err() != nil {
			return msg, ctx.Err()
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return msg, err
		}
		if chunk == nil || len(chunk.Choices) == 0 {
			continue
		}
		c := chunk.Choices[0]
		delta := c.Delta
		if delta == nil {
			delta = &c.Message
		}
		if c.FinishReason != "" {
			finish = c.FinishReason
		}
		if len(delta.ResponseOutput) > 0 {
			msg.ResponseOutput = delta.ResponseOutput
			msg.ResponseModel = delta.ResponseModel
		}
		llmstream.Accumulate(calls, delta.ToolCalls)
		if c.Phase == "commentary" || delta.Phase == "commentary" {
			continue
		}
		visible, _ := parser.Feed(delta.TextContent())
		if visible != "" {
			text.WriteString(visible)
			l.report("preview", text.String())
		}
	}
	if finish == "" {
		return msg, io.ErrUnexpectedEOF
	}
	if finish == "length" || finish == "content_filter" {
		return msg, errors.New("응답이 중간에 잘렸습니다. 모델을 확인한 뒤 이어서 진행하세요")
	}
	tail, _ := parser.Flush()
	text.WriteString(tail)
	msg.Content = text.String()
	msg.ToolCalls = llmstream.Finalize(calls)
	return msg, nil
}
