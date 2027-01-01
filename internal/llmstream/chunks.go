// Package llmstream parses incremental chat responses.
package llmstream

import (
	"github.com/snowmerak/q/v3/pkg/domain"
	llmprovider "github.com/snowmerak/q/v3/pkg/llm"
	"sort"
	"strings"
)

const (
	thinkOpenTag  = "<think>"
	thinkCloseTag = "</think>"
)

// Parser incrementally splits <think>...</think> spans from
// arbitrary streamed text chunks while keeping partial tag suffixes buffered
// across chunk boundaries.
type Parser struct {
	inThink bool
	pending string
}

func NewParser() *Parser {
	return &Parser{}
}

func (p *Parser) Feed(chunk string) (visible string, thinking string) {
	if chunk == "" {
		return "", ""
	}
	data := p.pending + chunk
	p.pending = ""

	var visBuf, thinkBuf strings.Builder
	for len(data) > 0 {
		target := thinkOpenTag
		dest := &visBuf
		if p.inThink {
			target = thinkCloseTag
			dest = &thinkBuf
		}

		idx := strings.IndexByte(data, '<')
		if idx < 0 {
			dest.WriteString(data)
			break
		}
		if idx > 0 {
			dest.WriteString(data[:idx])
			data = data[idx:]
		}

		if len(data) < len(target) {
			if strings.EqualFold(data, target[:len(data)]) {
				p.pending = data
				break
			}
			dest.WriteByte(data[0])
			data = data[1:]
			continue
		}

		if strings.EqualFold(data[:len(target)], target) {
			p.inThink = !p.inThink
			data = data[len(target):]
			continue
		}

		dest.WriteByte(data[0])
		data = data[1:]
	}
	return visBuf.String(), thinkBuf.String()
}

func (p *Parser) Flush() (visible string, thinking string) {
	if p.pending == "" {
		return "", ""
	}
	rem := p.pending
	p.pending = ""
	if p.inThink {
		return "", rem
	}
	return rem, ""
}

func Accumulate(acc map[int]*llmprovider.ToolCall, fragments []llmprovider.ToolCall) {
	for _, tc := range fragments {
		entry, ok := acc[tc.Index]
		if !ok {
			copied := tc
			acc[tc.Index] = &copied
			continue
		}
		if tc.ID != "" {
			entry.ID = tc.ID
		}
		if tc.Type != "" {
			entry.Type = tc.Type
		}
		if tc.Function.Name != "" {
			entry.Function.Name += tc.Function.Name
		}
		if tc.Function.Arguments != "" {
			entry.Function.Arguments += tc.Function.Arguments
		}
	}
}

func Finalize(acc map[int]*llmprovider.ToolCall) []llmprovider.ToolCall {
	if len(acc) == 0 {
		return nil
	}
	keys := make([]int, 0, len(acc))
	for k := range acc {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	out := make([]llmprovider.ToolCall, 0, len(keys))
	for _, k := range keys {
		tc := *acc[k]
		if tc.Type == "" {
			tc.Type = llmprovider.ToolTypeFunction
		}
		if tc.ID == "" {
			tc.ID = domain.NewID()
		}
		out = append(out, tc)
	}
	return out
}
