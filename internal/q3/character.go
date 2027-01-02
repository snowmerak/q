package q3

import (
	"cmp"
	"slices"

	"github.com/snowmerak/q/v3/pkg/domain"
	"github.com/snowmerak/q/v3/pkg/memory"
)

// Trait is a read-only projection. Old untyped edits are judgment principles.
// Evidence distinguishes host observations from verified user quotations.
type Trait struct {
	ID, Kind, Text string
	Project        bool
	Evidence       []string
}

func reflective(kind string) bool {
	return kind == "value" || kind == "persona" || kind == "relationship"
}

// ApplyValueEdits preserves surviving IDs and appends new IDs in edit order.
// Reconstruct links for existing Q3 books too, without replaying model calls.
func (b *Book) sources() map[string]Decision {
	out := map[string]Decision{}
	after := b.Values
	for i := len(b.Changes) - 1; i >= 0 && len(out) < len(b.Values); i-- {
		change := b.Changes[i]
		var added []string
		for _, v := range after {
			if !slices.ContainsFunc(change.Before, func(old domain.CharacterValue) bool { return old.ID == v.ID }) {
				added = append(added, v.ID)
			}
		}
		for _, d := range change.Edits {
			if d.Text == nil {
				continue
			}
			var id string
			if d.ID != nil {
				id = *d.ID
			} else if len(added) > 0 {
				id, added = added[0], added[1:]
			} else {
				continue
			}
			if _, seen := out[id]; !seen && slices.ContainsFunc(b.Values, func(v domain.CharacterValue) bool { return v.ID == id }) {
				out[id] = d
			}
		}
		after = change.Before
	}
	return out
}

func (a *Agent) Character(scope string) []Trait {
	var result []Trait
	scopes := []string{"general"}
	if scope != "general" {
		scopes = append(scopes, scope)
	}
	profile := a.Profile(scope)
	for _, key := range scopes {
		b := a.Learning.Books[key]
		if b == nil {
			continue
		}
		sources := b.sources()
		for _, v := range b.Values {
			source := sources[v.ID]
			kind := cmp.Or(source.Kind, "value")
			if kind != "value" && profile[kind] != "" {
				continue
			}
			t := Trait{ID: v.ID, Kind: kind, Text: v.Text, Project: key != "general"}
			for _, idx := range source.Evidence {
				if idx < 0 || idx >= len(b.Observations) {
					continue
				}
				c := b.Observations[idx]
				if c.verifiedTrait() && c.Kind == kind {
					quote, _ := memory.TruncateRunes(c.Quote, 160)
					if c.Source == "execution" {
						quote = "도구 실행 · " + quote
					}
					t.Evidence = append(t.Evidence, quote)
				}
			}
			result = append(result, t)
		}
	}
	return result
}

func (a *Agent) CurrentValues(scope string) []domain.CharacterValue {
	result := []domain.CharacterValue{}
	for _, t := range a.Character(scope) {
		if t.Kind == "value" {
			result = append(result, domain.CharacterValue{ID: t.ID, Text: t.Text})
		}
	}
	return result
}
