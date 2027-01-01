package llmprovider

import (
	"bytes"
	"encoding/json"
	"maps"
	"strconv"
)

// Usage holds cumulative counts. Reasoning is part of completion_tokens,
// and cache reads/writes are part of prompt_tokens. The zero value denotes
// missing usage. Use UsageCounts for providers that report explicit zeros.
type Usage struct {
	PromptTokens      int
	CompletionTokens  int
	TotalTokens       int
	PromptDetails     *TokenDetails
	CompletionDetails *CompletionTokenDetails
	Cost              *float64
	CostEstimated     bool
	CostCurrency      string

	known usageMask
	extra *usageExtra
}

type CompletionTokenDetails struct {
	ReasoningTokens int `json:"reasoning_tokens"`
}

type usageMask uint8

const (
	inputKnown usageMask = 1 << iota
	outputKnown
	totalKnown
	readKnown
	writeKnown
)

// Keep provider extensions (audio tokens, cost breakdowns, etc.) on the wire.
type usageExtra struct {
	top, input, output map[string]any
}

type UsageCounts struct {
	Input, Output, Total             *int
	CacheRead, CacheWrite, Reasoning *int
}

func (c UsageCounts) Normalize() Usage {
	var u Usage
	if c.Input != nil {
		u.PromptTokens = *c.Input
		u.known |= inputKnown
	}
	if c.Output != nil {
		u.CompletionTokens = *c.Output
		u.known |= outputKnown
	}
	if c.Total != nil {
		u.TotalTokens = *c.Total
		u.known |= totalKnown
	} else if c.Input != nil && c.Output != nil {
		u.TotalTokens = *c.Input + *c.Output
	}
	if c.CacheRead != nil || c.CacheWrite != nil {
		u.PromptDetails = &TokenDetails{}
		if c.CacheRead != nil {
			u.PromptDetails.CachedTokens = *c.CacheRead
			u.known |= readKnown
		}
		if c.CacheWrite != nil {
			u.PromptDetails.CacheWriteTokens = *c.CacheWrite
			u.known |= writeKnown
		}
	}
	if c.Reasoning != nil {
		u.CompletionDetails = &CompletionTokenDetails{ReasoningTokens: *c.Reasoning}
	}
	return u
}

func (u Usage) Available() bool {
	return u.known != 0 || u.PromptTokens != 0 || u.CompletionTokens != 0 || u.TotalTokens != 0 ||
		u.PromptDetails != nil || u.CompletionDetails != nil || u.Cost != nil || u.extra != nil
}

// CacheCounts preserves the distinction between absent and explicitly zero
// counters, including when a provider only reports one of them.
func (u Usage) CacheCounts() (read, write *int) {
	if d := u.PromptDetails; d != nil {
		if u.known&readKnown != 0 || d.CachedTokens != 0 {
			read = new(d.CachedTokens)
		}
		if u.known&writeKnown != 0 || d.CacheWriteTokens != 0 {
			write = new(d.CacheWriteTokens)
		}
	}
	return
}

func (u Usage) OrNil() *Usage {
	if !u.Available() {
		return nil
	}
	return &u
}

func count(m map[string]any, keys ...string) *int {
	for _, k := range keys {
		switch n := m[k].(type) {
		case int:
			return &n
		case json.Number:
			if v, err := strconv.Atoi(n.String()); err == nil {
				return &v
			}
		}
	}
	return nil
}

func number(v any) *float64 {
	switch n := v.(type) {
	case float64:
		return &n
	case json.Number:
		if f, err := n.Float64(); err == nil {
			return &f
		}
	}
	return nil
}

func (u *Usage) UnmarshalJSON(data []byte) error {
	var fields map[string]any
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	if err := d.Decode(&fields); err != nil {
		return err
	}
	*u = decodeUsage(fields)
	return nil
}

// AgentUsage accepts ACP and Codex counters without exposing unrelated session
// metadata (e.g. context window size) as per-request usage.
func AgentUsage(data json.RawMessage) Usage {
	var m map[string]any
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	if d.Decode(&m) != nil {
		return Usage{}
	}
	c := UsageCounts{
		Input:      count(m, "inputTokens", "input_tokens", "prompt_tokens"),
		Output:     count(m, "outputTokens", "output_tokens", "completion_tokens"),
		Total:      count(m, "totalTokens", "total_tokens"),
		CacheRead:  count(m, "cachedReadTokens", "cached_read_tokens", "cachedInputTokens", "cached_input_tokens"),
		CacheWrite: count(m, "cachedWriteTokens", "cached_write_tokens", "cacheWriteInputTokens", "cache_write_input_tokens"),
		Reasoning:  count(m, "thoughtTokens", "thought_tokens", "reasoningTokens", "reasoning_tokens", "reasoningOutputTokens", "reasoning_output_tokens"),
	}
	// Some ACP agents (including AGY) report uncached input, whereas Codex
	// counts cache hits in inputTokens. Adjust only when the reported total
	// accounts for the exact difference, so cached tokens are counted once.
	if c.Total != nil && c.Input != nil && c.Output != nil {
		gap := *c.Total - *c.Input - *c.Output
		var read, write int
		if c.CacheRead != nil {
			read = *c.CacheRead
		}
		if c.CacheWrite != nil {
			write = *c.CacheWrite
		}
		if gap > 0 && (gap == read || gap == write || gap == read+write) {
			c.Input = new(*c.Input + gap)
		}
	}
	u := c.Normalize()
	u.readCost(m)
	return u
}

func (u *Usage) readCost(m map[string]any) {
	u.CostCurrency, _ = m["cost_currency"].(string)
	u.CostEstimated, _ = m["cost_is_estimated"].(bool)
	u.Cost = number(m["cost"])
	if cost, ok := m["cost"].(map[string]any); ok {
		u.Cost = number(cost["amount"])
		u.CostCurrency, _ = cost["currency"].(string)
	}
	if u.Cost == nil {
		u.Cost = number(m["estimated_cost"])
		u.CostEstimated = u.Cost != nil
	}
}

// decodeUsage consumes a private map, retaining unknown fields at each level.
func decodeUsage(m map[string]any) Usage {
	in, _ := m["prompt_tokens_details"].(map[string]any)
	if in == nil {
		in, _ = m["input_tokens_details"].(map[string]any)
	}
	out, _ := m["completion_tokens_details"].(map[string]any)
	if out == nil {
		out, _ = m["output_tokens_details"].(map[string]any)
	}
	c := UsageCounts{
		Input:      count(m, "prompt_tokens", "input_tokens", "total_input_tokens"),
		Output:     count(m, "completion_tokens", "output_tokens", "total_output_tokens"),
		Total:      count(m, "total_tokens"),
		CacheRead:  count(in, "cached_tokens", "cache_read_tokens"),
		CacheWrite: count(in, "cache_write_tokens", "cache_creation_tokens"),
		Reasoning:  count(out, "reasoning_tokens"),
	}
	if c.Reasoning == nil {
		c.Reasoning = count(m, "reasoning_tokens")
	}
	if c.CacheRead == nil {
		c.CacheRead = count(m, "cached_tokens", "cache_read_input_tokens")
	}
	if c.CacheWrite == nil {
		c.CacheWrite = count(m, "cache_write_tokens", "cache_creation_input_tokens")
	}
	u := c.Normalize()
	u.readCost(m)
	for _, key := range []string{"prompt_tokens", "input_tokens", "total_input_tokens", "completion_tokens", "output_tokens", "total_output_tokens", "total_tokens", "prompt_tokens_details", "input_tokens_details", "completion_tokens_details", "output_tokens_details", "cost", "cost_is_estimated", "cost_currency"} {
		delete(m, key)
	}
	delete(in, "cached_tokens")
	delete(in, "cache_write_tokens")
	delete(out, "reasoning_tokens")
	if len(m)+len(in)+len(out) > 0 {
		u.extra = &usageExtra{m, in, out}
	}
	return u
}

func (u Usage) fields(responses bool) map[string]any {
	if !u.Available() {
		return nil
	}
	m, in, out := map[string]any{}, map[string]any{}, map[string]any{}
	if u.extra != nil {
		maps.Copy(m, u.extra.top)
		maps.Copy(in, u.extra.input)
		maps.Copy(out, u.extra.output)
	}
	input, output := "prompt_tokens", "completion_tokens"
	if responses {
		input, output = "input_tokens", "output_tokens"
	}
	if u.known&inputKnown != 0 || u.PromptTokens != 0 {
		m[input] = u.PromptTokens
	}
	if u.known&outputKnown != 0 || u.CompletionTokens != 0 {
		m[output] = u.CompletionTokens
	}
	if u.known&totalKnown != 0 || u.TotalTokens != 0 {
		m["total_tokens"] = u.TotalTokens
	} else if m[input] != nil && m[output] != nil {
		m["total_tokens"] = u.PromptTokens + u.CompletionTokens
	}
	read, write := u.CacheCounts()
	if read != nil {
		in["cached_tokens"] = *read
	}
	if write != nil {
		in["cache_write_tokens"] = *write
	}
	if d := u.CompletionDetails; d != nil {
		out["reasoning_tokens"] = d.ReasoningTokens
	}
	if len(in) > 0 {
		m[input+"_details"] = in
	}
	if len(out) > 0 {
		m[output+"_details"] = out
	}
	if u.Cost != nil {
		m["cost"] = *u.Cost
		m["cost_is_estimated"] = u.CostEstimated
		if u.CostCurrency != "" {
			m["cost_currency"] = u.CostCurrency
		}
	}
	return m
}

func (u Usage) MarshalJSON() ([]byte, error)   { return json.Marshal(u.fields(false)) }
func (u Usage) ResponseFields() map[string]any { return u.fields(true) }

// Merge overlays cumulative snapshots without adding duplicate counts. Sparse
// final events retain earlier cache, reasoning and cost details.
func (u *Usage) Merge(next Usage) {
	if !next.Available() {
		return
	}
	if !u.Available() {
		*u = next
		return
	}
	dst, src := u.fields(false), next.fields(false)
	for k, v := range src {
		a, aok := dst[k].(map[string]any)
		b, bok := v.(map[string]any)
		if aok && bok && (k == "prompt_tokens_details" || k == "completion_tokens_details") {
			maps.Copy(a, b)
		} else {
			dst[k] = v
		}
	}
	if src["total_tokens"] == nil && (src["prompt_tokens"] != nil || src["completion_tokens"] != nil) && dst["prompt_tokens"] != nil && dst["completion_tokens"] != nil {
		delete(dst, "total_tokens")
	}
	*u = decodeUsage(dst)
}
