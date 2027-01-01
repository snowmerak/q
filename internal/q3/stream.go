package q3

import (
	"context"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/snowmerak/q/v3/internal/llmstream"
	llm "github.com/snowmerak/q/v3/pkg/llm"
)

var errEmptyResponse = errors.New("모델 응답이 비어 있습니다. 모델을 확인한 뒤 이어서 진행하세요")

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
func (l *Loop) complete(ctx context.Context, req llm.ChatRequest) (reply llm.Message, resultErr error) {
	start := time.Now()
	var usage llm.Usage
	defer func() { (meter{l.Agent, l.Session}).add("chat", req.Model, start, usage, resultErr) }()

	l.report("generate", "")
	var msg llm.Message
	client, ok := l.Client.(streamClient)
	if !ok || l.Progress == nil {
		resp, err := l.Client.Chat(ctx, req)
		if resp != nil {
			usage = resp.Usage
		}
		if err != nil {
			return msg, err
		}
		if resp == nil || len(resp.Choices) == 0 {
			return msg, errEmptyResponse
		}
		c := resp.Choices[0]
		if err := finishError(c.FinishReason); err != nil {
			return msg, err
		}
		if c.Message.TextContent() == "" && len(c.Message.ToolCalls) == 0 {
			return msg, errEmptyResponse
		}
		if c.Message.Content != "" {
			l.report("preview", c.Message.Content)
		}
		return c.Message, ctx.Err()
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
		if chunk != nil && chunk.Usage != nil {
			usage.Merge(*chunk.Usage)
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
	if err := finishError(finish); err != nil {
		return msg, err
	}
	tail, _ := parser.Flush()
	text.WriteString(tail)
	msg.Content = text.String()
	if tail != "" {
		l.report("preview", msg.Content)
	}
	msg.ToolCalls = llmstream.Finalize(calls)
	if msg.Content == "" && len(calls) == 0 {
		return msg, errEmptyResponse
	}
	return msg, nil
}

func finishError(reason string) error {
	switch reason {
	case "cancelled", "canceled":
		return context.Canceled
	case "length":
		return errors.New("응답이 길이 한도에서 잘렸습니다. 압축하거나 모델을 변경하고 이어서 진행하세요")
	case "content_filter":
		return errors.New("모델에서 응답을 차단했습니다. 요청을 취소한 뒤 내용을 확인하세요")
	}
	return nil
}
