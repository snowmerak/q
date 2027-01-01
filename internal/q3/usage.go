package q3

import (
	"context"
	"errors"
	"time"

	llm "github.com/snowmerak/q/v3/pkg/llm"
)

// Keep totals, not prompts or raw provider metrics. A missing count is distinct
// from a reported zero; no prices are inferred from model names.
type Metric struct {
	Kind, Model                                                      string
	Calls, Failed, Cancelled, Reported, Input, Output, Total, Millis int64
}
type Window struct {
	Model       string
	Used, Limit int
}
type meterKey struct{}
type meter struct {
	agent   *Agent
	session *Session
}

func (l *Loop) Meter(ctx context.Context) context.Context {
	return context.WithValue(ctx, meterKey{}, meter{l.Agent, l.Session})
}
func (m meter) add(kind, model string, start time.Time, u llm.Usage, err error) {
	if m.agent == nil {
		return
	}
	elapsed := time.Since(start).Milliseconds()
	add := func(rows *[]Metric) {
		var row *Metric
		for i := range *rows {
			r := &(*rows)[i]
			if r.Kind == kind && r.Model == model {
				row = r
				break
			}
		}
		if row == nil {
			*rows = append(*rows, Metric{Kind: kind, Model: model})
			row = &(*rows)[len(*rows)-1]
		}
		row.Calls++
		row.Millis += elapsed
		if errors.Is(err, context.Canceled) {
			row.Cancelled++
		} else if err != nil {
			row.Failed++
		}
		if u.Available() {
			row.Reported++
			row.Input += int64(u.PromptTokens)
			row.Output += int64(u.CompletionTokens)
			row.Total += int64(max(u.TotalTokens, u.PromptTokens+u.CompletionTokens))
		}
	}
	add(&m.agent.Usage)
	if m.session != nil {
		add(&m.session.Usage)
	}
}
func measured(ctx context.Context, kind, model string, start time.Time, u llm.Usage, err error) {
	m, _ := ctx.Value(meterKey{}).(meter)
	m.add(kind, model, start, u, err)
}
func (l *Loop) chat(ctx context.Context, kind, sid string, req llm.ChatRequest) (*llm.ChatResponse, error) {
	m := meter{agent: l.Agent}
	if l.Agent != nil {
		for _, s := range l.Agent.Sessions {
			if s.ID == sid {
				m.session = s
				break
			}
		}
	}
	start := time.Now()
	resp, err := l.Client.Chat(ctx, req)
	var u llm.Usage
	if resp != nil {
		u = resp.Usage
	}
	if err == nil && (resp == nil || len(resp.Choices) == 0) {
		err = errors.New("model returned no choices")
	}
	m.add(kind, req.Model, start, u, err)
	return resp, err
}
