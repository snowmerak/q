package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	pathpkg "path"
	"slices"
	"strings"

	"github.com/snowmerak/q/v2/pkg/domain"
	"github.com/snowmerak/q/v2/pkg/memory"
)

const (
	skillToolName       = "get_skill"
	skillRetentionRatio = 0.10
)

func retainedSkillKey(name, path string) string {
	path = strings.TrimSpace(path)
	if path == "" || path == "." {
		path = "SKILL.md"
	} else {
		path = pathpkg.Clean(strings.ReplaceAll(path, "\\", "/"))
	}
	return strings.ToLower(strings.TrimSpace(name)) + "\x00" + path
}

func skillContentDigest(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

func mergeRetainedSkills(existing, added []domain.RetainedSkill) []domain.RetainedSkill {
	seen := make(map[string]struct{})
	var merged []domain.RetainedSkill
	for _, sk := range slices.Backward(slices.Concat(existing, added)) {
		if strings.TrimSpace(sk.Name) == "" || sk.Content == "" {
			continue
		}
		key := retainedSkillKey(sk.Name, sk.Path)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		merged = append(merged, sk)
	}
	slices.Reverse(merged)
	return merged
}

func retainRecentSkills(skills []domain.RetainedSkill, contextWindow int) []domain.RetainedSkill {
	if contextWindow <= 0 || len(skills) == 0 {
		return nil
	}
	budget := max(1, int(float64(contextWindow)*skillRetentionRatio))
	seen := make(map[string]struct{})
	var selected []domain.RetainedSkill
	used := 0
	for _, sk := range slices.Backward(skills) {
		key := retainedSkillKey(sk.Name, sk.Path)
		if _, ok := seen[key]; ok {
			continue
		}
		cost := memory.EstimateTokens(sk.Content) + 16
		if len(selected) > 0 && used+cost > budget {
			break
		}
		seen[key] = struct{}{}
		selected = append(selected, sk)
		used += cost
	}
	slices.Reverse(selected)
	return selected
}

func diffRetainedSkills(prev, cur []domain.RetainedSkill) []domain.RetainedSkill {
	byKey := make(map[string]domain.RetainedSkill, len(prev))
	for _, sk := range prev {
		byKey[retainedSkillKey(sk.Name, sk.Path)] = sk
	}
	var added []domain.RetainedSkill
	for _, sk := range cur {
		if old, ok := byKey[retainedSkillKey(sk.Name, sk.Path)]; ok {
			if sk.Digest != "" && old.Digest != "" {
				if sk.Digest == old.Digest {
					continue
				}
			} else if sk.Content == old.Content {
				continue
			}
		}
		added = append(added, sk)
	}
	return added
}

func renderRetainedSkillsBlock(skills []domain.RetainedSkill, heading string) string {
	if len(skills) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(heading)
	for _, sk := range skills {
		fmt.Fprintf(&b, "\n\n### [Skill: %s]", sk.Name)
		if sk.Path != "" {
			fmt.Fprintf(&b, " (%s)", sk.Path)
		}
		b.WriteByte('\n')
		b.WriteString(sk.Content)
	}
	return b.String()
}

func hasUnchangedSkillInContext(member domain.RoomMember, turnLoaded []domain.RetainedSkill, name, path, digest string) bool {
	if digest == "" {
		return false
	}
	var active []domain.RetainedSkill
	pc := member.ActorState.PromptCache
	switch {
	case pc == nil:
		active = member.ActorState.RetainedSkills
	case pc.LastEmitted != nil:
		active = pc.LastEmitted.RetainedSkills
	case pc.Baseline != nil:
		active = pc.Baseline.RetainedSkills
	}
	key := retainedSkillKey(name, path)
	for _, skills := range [][]domain.RetainedSkill{turnLoaded, active} {
		for _, sk := range slices.Backward(skills) {
			if retainedSkillKey(sk.Name, sk.Path) == key {
				return sk.Digest == digest
			}
		}
	}
	return false
}

func formatSkillReuseNotice(name, path, digest string) string {
	b, _ := json.Marshal(map[string]any{
		"skill":              map[string]string{"name": name, "digest": digest},
		"path":               path,
		"already_in_context": true,
		"message":            "This unchanged skill resource is already in the current context. Follow its complete text already loaded in context and read it again only if it changes or is dropped after compaction.",
	})
	return string(b)
}
