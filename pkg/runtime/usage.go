package runtime

import (
	"context"

	"github.com/snowmerak/q/v2/pkg/domain"
	llmprovider "github.com/snowmerak/q/v2/pkg/llm"
	"github.com/snowmerak/q/v2/pkg/memory"
	"github.com/snowmerak/q/v2/pkg/storage"
)

// RecordUsage persists reported token counts without affecting the caller's result.
func RecordUsage(ctx context.Context, rdb storage.RDBStore, roomID, turnID, characterID, category, model string, u llmprovider.Usage) {
	if rdb == nil {
		return
	}
	ev := domain.UsageEvent{
		RoomID: roomID, TurnID: turnID, CharacterID: characterID, Category: category, Model: model,
		PromptTokens: int64(u.PromptTokens), CompletionTokens: int64(u.CompletionTokens), TotalTokens: int64(u.TotalTokens),
	}
	if ev.TotalTokens == 0 {
		ev.TotalTokens = ev.PromptTokens + ev.CompletionTokens
	}
	if u.PromptDetails != nil {
		ev.CachedTokens = int64(u.PromptDetails.CachedTokens)
		ev.CacheWriteTokens = int64(u.PromptDetails.CacheWriteTokens)
	}
	if ev.PromptTokens == 0 && ev.CompletionTokens == 0 && ev.TotalTokens == 0 && ev.CachedTokens == 0 && ev.CacheWriteTokens == 0 {
		return
	}
	ev.ID = domain.NewID()
	ev.CreatedAt = domain.NowMS()
	_ = rdb.Usage().Record(ctx, ev)
}

type usageChat struct {
	base      memory.ChatCompleter
	rdb       storage.RDBStore
	roomID    string
	turnID    string
	character string
	category  string
}

// NewUsageChat wraps a completer with best-effort usage recording.
func NewUsageChat(base memory.ChatCompleter, rdb storage.RDBStore, roomID, turnID, characterID, category string) memory.ChatCompleter {
	if base == nil || rdb == nil {
		return base
	}
	return usageChat{base: base, rdb: rdb, roomID: roomID, turnID: turnID, character: characterID, category: category}
}

func (c usageChat) Chat(ctx context.Context, req llmprovider.ChatRequest) (*llmprovider.ChatResponse, error) {
	resp, err := c.base.Chat(ctx, req)
	if resp != nil {
		model := resp.Model
		if model == "" {
			model = req.Model
		}
		RecordUsage(ctx, c.rdb, c.roomID, c.turnID, c.character, c.category, model, resp.Usage)
	}
	return resp, err
}
