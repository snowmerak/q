package q3

import (
	"context"
	"errors"
	"time"

	llm "github.com/snowmerak/q/v3/pkg/llm"
	"github.com/snowmerak/q/v3/pkg/llm/gateway"
)

// Keep totals, not prompts or raw provider metrics. A missing count is distinct
// from a reported zero; no prices are inferred from model names.
type Metric struct {
	Kind, Model                                                      string
	Calls, Failed, Cancelled, Reported, Input, Output, Total, Millis int64
	CacheRead, CacheWrite, CacheReadsReported, CacheWritesReported   int64
	// Only compare tokens from calls that reported both counts.
	CacheHitTokens, CacheInputTokens int64
}

// Daily aggregates survive session deletion. Hourly detail is needed only
// for the most recent 24 buckets. Neither contains session IDs or payloads.
type Traffic struct {
	Daily  map[string][]Metric `json:",omitempty"`
	Hourly map[int64][]Metric  `json:",omitempty"`
}

func (t *Traffic) record(now time.Time, add func(*[]Metric)) {
	if t.Daily == nil {
		t.Daily = make(map[string][]Metric)
	}
	day := now.Format(time.DateOnly)
	rows := t.Daily[day]
	add(&rows)
	t.Daily[day] = rows

	if t.Hourly == nil {
		t.Hourly = make(map[int64][]Metric)
	}
	hour := now.Unix() / 3600
	for stamp := range t.Hourly {
		if stamp <= hour-24 {
			delete(t.Hourly, stamp)
		}
	}
	rows = t.Hourly[hour]
	add(&rows)
	t.Hourly[hour] = rows
}

type Window struct {
	Estimated   bool `json:",omitempty"`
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
	now := time.Now()
	elapsed := now.Sub(start).Milliseconds()
	read, write := u.CacheCounts()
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
			if read != nil {
				row.CacheReadsReported++
				row.CacheRead += int64(*read)
				if u.PromptTokens > 0 && *read >= 0 && *read <= u.PromptTokens {
					row.CacheHitTokens += int64(*read)
					row.CacheInputTokens += int64(u.PromptTokens)
				}
			}
			if write != nil {
				row.CacheWritesReported++
				row.CacheWrite += int64(*write)
			}
		}
	}
	add(&m.agent.Usage)
	m.agent.Traffic.record(now, add)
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
		if sid != "" && req.ConversationID == "" {
			req.ConversationID = gateway.CacheConversationID("q3", l.Agent.ID, sid, req.Model, kind)
		}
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
