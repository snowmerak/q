package memory

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/snowmerak/q/v3/pkg/domain"
)

var ErrValuesTooLarge = errors.New("memory: character values exceed budget")

const (
	maxValueEdits     = 256
	maxValueTextRunes = 4000
)

// ValueEdit expresses one add/update/remove operation returned by consolidation.
type ValueEdit struct {
	ID   *string `json:"id"`
	Text *string `json:"text"`
}

// RenderValues formats character values consistently for token accounting and prompts.
func RenderValues(values []domain.CharacterValue) string {
	if len(values) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("Current Values\n")
	for _, v := range values {
		b.WriteString(v.ID)
		b.WriteString(": ")
		b.WriteString(v.Text)
		b.WriteByte('\n')
	}
	return b.String()
}

// AssertValuesBudget rejects value sets exceeding ownBudget * maxRatio.
func AssertValuesBudget(values []domain.CharacterValue, ownBudget int, maxRatio float64) error {
	if len(values) == 0 || ownBudget <= 0 || maxRatio <= 0 {
		return nil
	}
	tokens := EstimateTokens(RenderValues(values))
	limit := int(float64(ownBudget) * maxRatio)
	if tokens > limit {
		return fmt.Errorf("%w: %d > %d tokens", ErrValuesTooLarge, tokens, limit)
	}
	return nil
}

// ApplyValueEdits validates and applies value edits onto prev deterministically.
func ApplyValueEdits(prev []domain.CharacterValue, jobID string, edits []ValueEdit) ([]domain.CharacterValue, error) {
	if len(edits) > maxValueEdits {
		return nil, fmt.Errorf("memory: value edits exceed max %d", maxValueEdits)
	}
	byID := make(map[string]string, len(prev))
	order := make([]string, 0, len(prev))
	for _, v := range prev {
		byID[v.ID] = v.Text
		order = append(order, v.ID)
	}
	changed := make(map[string]struct{})

	for idx, edit := range edits {
		if edit.ID == nil && edit.Text == nil {
			return nil, errors.New("memory: value edit cannot have both null id and null text")
		}
		if edit.ID != nil {
			id := *edit.ID
			if _, exists := byID[id]; !exists {
				return nil, fmt.Errorf("memory: value edit references unknown id %q", id)
			}
			if _, dup := changed[id]; dup {
				return nil, fmt.Errorf("memory: duplicate edit for value id %q", id)
			}
			changed[id] = struct{}{}
			if edit.Text == nil {
				delete(byID, id)
				continue
			}
			txt := strings.TrimSpace(*edit.Text)
			if txt == "" || utf8.RuneCountInString(txt) > maxValueTextRunes {
				return nil, fmt.Errorf("memory: invalid replacement text for value %q", id)
			}
			byID[id] = txt
			continue
		}

		txt := strings.TrimSpace(*edit.Text)
		if txt == "" || utf8.RuneCountInString(txt) > maxValueTextRunes {
			return nil, errors.New("memory: invalid new value text")
		}
		newID := "v-" + domain.HashInput(jobID + ":" + strconv.Itoa(idx))[:16]
		for slices.Contains(order, newID) {
			newID += "x"
		}
		order = append(order, newID)
		byID[newID] = txt
	}

	out := make([]domain.CharacterValue, 0, len(order))
	for _, id := range order {
		if txt, ok := byID[id]; ok {
			out = append(out, domain.CharacterValue{ID: id, Text: txt})
		}
	}
	return out, nil
}
