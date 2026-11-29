package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"

	sdk "github.com/snowmerak/decisions"
	llmprovider "github.com/snowmerak/q/v2/pkg/llm"
	"github.com/snowmerak/q/v2/pkg/llm/decisions"
	"github.com/snowmerak/q/v2/pkg/memory"
	"github.com/snowmerak/q/v2/pkg/task"
)

const (
	maxAutoSkillQueries        = 3
	maxAutoSkillSearchPerQuery = 8
	maxAutoSkillCandidates     = 12
	maxAutoSkillHints          = 4
)

var skillMentionRE = regexp.MustCompile(`(?:^|[\s(\[{"'\x60])\$([a-zA-Z0-9][a-zA-Z0-9._-]*)`)

type SkillRecallInput struct {
	ActorName          string
	UserName           string
	WorkDir            string
	CurrentText        string
	Recent             []memory.RecentExcerpt
	DecisionModel      string
	RecallPlannerModel string
}

func extractExplicitSkillMentions(text string, available []task.SkillSummary) []task.SkillSummary {
	matches := skillMentionRE.FindAllStringSubmatch(text, -1)
	if len(matches) == 0 || len(available) == 0 {
		return nil
	}
	byLowerName := make(map[string]task.SkillSummary, len(available))
	for _, sk := range available {
		byLowerName[strings.ToLower(sk.Name)] = sk
	}
	seen := make(map[string]struct{}, len(matches))
	var out []task.SkillSummary
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(m[1]))
		if _, dup := seen[key]; dup {
			continue
		}
		if sk, ok := byLowerName[key]; ok {
			seen[key] = struct{}{}
			out = append(out, sk)
		}
	}
	return out
}

func skillSummariesToRecalled(skills []task.SkillSummary) []memory.RecalledItem {
	if len(skills) == 0 {
		return nil
	}
	limit := min(len(skills), maxAutoSkillHints)
	out := make([]memory.RecalledItem, 0, limit)
	for _, sk := range skills[:limit] {
		desc, truncated := memory.TruncateRunes(strings.TrimSpace(sk.Description), 400)
		out = append(out, memory.RecalledItem{
			ID:         sk.Name,
			Kind:       "skill",
			AuthorName: sk.Name,
			Text:       desc,
			Truncated:  truncated,
		})
	}
	return out
}

func planSkillQueries(ctx context.Context, deps memory.Deps, input SkillRecallInput) []string {
	fallback := strings.TrimSpace(input.CurrentText)
	if deps.Chat == nil || strings.TrimSpace(input.RecallPlannerModel) == "" {
		if fallback == "" {
			return nil
		}
		return []string{fallback}
	}
	effort := ""
	if deps.Models != nil {
		if meta, err := deps.Models.Model(ctx, input.RecallPlannerModel); err == nil && meta.Capabilities != nil && meta.Capabilities.Reasoning != nil {
			efforts := meta.Capabilities.Reasoning.SupportedEfforts
			switch {
			case slices.Contains(efforts, "minimal"):
				effort = "minimal"
			case slices.Contains(efforts, "low"):
				effort = "low"
			}
		}
	}

	payloadBytes, _ := json.Marshal(map[string]any{
		"actor":      input.ActorName,
		"work_dir":   input.WorkDir,
		"recent":     input.Recent,
		"current":    input.CurrentText,
		"maxQueries": maxAutoSkillQueries,
	})
	resp, err := deps.Chat.Chat(ctx, llmprovider.ChatRequest{
		Model:           input.RecallPlannerModel,
		ReasoningEffort: effort,
		Messages: []llmprovider.Message{
			{
				Role: llmprovider.RoleSystem,
				Content: "Produce JSON only: {\"queries\":[\"short English search keywords\"]}. " +
					"Translate non-English requests into 1 to 3 concise English keyword queries for searching Agent Skills (domain, tools, task type, or style). " +
					"Return {\"queries\":[]} if no skill search is needed.",
			},
			{
				Role:    llmprovider.RoleUser,
				Content: string(payloadBytes),
			},
		},
	})
	if err != nil || resp == nil || len(resp.Choices) == 0 {
		if fallback == "" {
			return nil
		}
		return []string{fallback}
	}
	raw := memory.ExtractJSON(resp.Choices[0].Message.TextContent())
	var decoded struct {
		Queries []string `json:"queries"`
	}
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		if fallback == "" {
			return nil
		}
		return []string{fallback}
	}
	out := make([]string, 0, maxAutoSkillQueries)
	for _, q := range decoded.Queries {
		q = strings.TrimSpace(q)
		if q == "" {
			continue
		}
		out = append(out, q)
		if len(out) >= maxAutoSkillQueries {
			break
		}
	}
	if len(out) == 0 && fallback != "" {
		out = append(out, fallback)
	}
	return out
}

func recallRelevantSkills(ctx context.Context, skills *task.SkillStore, deps memory.Deps, input SkillRecallInput) []memory.RecalledItem {
	if skills == nil || strings.TrimSpace(input.CurrentText) == "" {
		return nil
	}
	available := skills.ListSkillsForWorkDir(input.WorkDir)
	if len(available) == 0 {
		return nil
	}

	explicitMatches := extractExplicitSkillMentions(input.CurrentText, available)
	if deps.Decisions == nil || strings.TrimSpace(input.DecisionModel) == "" {
		return skillSummariesToRecalled(explicitMatches)
	}

	// Step 1: Decisions gate (needs_skills) unless caller already named $skill explicitly.
	if len(explicitMatches) == 0 {
		gateResp, err := deps.Decisions.Evaluate(ctx, input.DecisionModel, sdk.Input{
			State: map[string]any{
				"actor":    input.ActorName,
				"user":     input.UserName,
				"work_dir": input.WorkDir,
				"recent":   input.Recent,
				"current":  input.CurrentText,
			},
		}, sdk.Questions{
			"needs_skills": sdk.NoulQuestion{
				Instructions: "Does `current` involve substantive technical, engineering, architecture, debugging, documentation, research, or creative-writing work that would benefit from consulting specialized Agent Skills? Return false for greetings, casual small talk, brief acknowledgments, or simple emotional conversation.",
			},
		})
		if err != nil {
			return nil
		}
		if positive, posErr := decisions.Positive(gateResp, "needs_skills"); posErr != nil || !positive {
			return nil
		}
	}

	// Step 2: Query planner (handles Korean -> English skill keywords).
	queries := planSkillQueries(ctx, deps, input)
	if len(queries) == 0 {
		return skillSummariesToRecalled(explicitMatches)
	}

	// Step 3: Indexed hybrid/BM25 search across workspace + global skills.
	explicitSet := make(map[string]struct{}, len(explicitMatches))
	for _, sk := range explicitMatches {
		explicitSet[strings.ToLower(sk.Name)] = struct{}{}
	}

	merged := make(map[string]task.SkillHit)
	for _, q := range queries {
		hits := skills.SearchSkills(ctx, input.WorkDir, q, maxAutoSkillSearchPerQuery)
		for _, h := range hits {
			key := strings.ToLower(h.Name)
			if _, alreadyExplicit := explicitSet[key]; alreadyExplicit {
				continue
			}
			prev, exists := merged[key]
			if !exists || h.Score > prev.Score {
				merged[key] = h
			}
		}
	}

	if len(merged) == 0 {
		return skillSummariesToRecalled(explicitMatches)
	}

	ranked := make([]task.SkillHit, 0, len(merged))
	for _, h := range merged {
		ranked = append(ranked, h)
	}
	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].Score != ranked[j].Score {
			return ranked[i].Score > ranked[j].Score
		}
		return ranked[i].Name < ranked[j].Name
	})
	if len(ranked) > maxAutoSkillCandidates {
		ranked = ranked[:maxAutoSkillCandidates]
	}

	// Step 4: Decisions selection across candidate skills.
	questions := make(sdk.Questions, len(ranked))
	candidatesPayload := make([]map[string]any, len(ranked))
	for i, hit := range ranked {
		key := fmt.Sprintf("s%d", i)
		questions[key] = sdk.NoulQuestion{
			Instructions: "Is this Agent Skill directly applicable and helpful for carrying out `current`? Select only the most relevant skills (usually 1-4) and reject generic or unrelated ones.",
		}
		candidatesPayload[i] = map[string]any{
			"key":         key,
			"name":        hit.Name,
			"description": hit.Description,
		}
	}

	selResp, err := deps.Decisions.Evaluate(ctx, input.DecisionModel, sdk.Input{
		State: map[string]any{
			"current":    input.CurrentText,
			"actor":      input.ActorName,
			"work_dir":   input.WorkDir,
			"candidates": candidatesPayload,
		},
	}, questions)
	if err != nil || selResp == nil {
		return skillSummariesToRecalled(explicitMatches)
	}

	type scoredSkill struct {
		sk   task.SkillSummary
		prob float64
	}
	var chosen []scoredSkill
	for i, hit := range ranked {
		ans, ok := selResp.Answers[fmt.Sprintf("s%d", i)]
		if !ok {
			continue
		}
		noul, ok := ans.(sdk.NoulAnswer)
		if !ok || noul.Probability < 0.5 {
			continue
		}
		chosen = append(chosen, scoredSkill{sk: hit.SkillSummary, prob: noul.Probability})
	}
	sort.SliceStable(chosen, func(i, j int) bool {
		return chosen[i].prob > chosen[j].prob
	})

	combined := make([]task.SkillSummary, 0, maxAutoSkillHints)
	combined = append(combined, explicitMatches...)
	for _, c := range chosen {
		if len(combined) >= maxAutoSkillHints {
			break
		}
		combined = append(combined, c.sk)
	}
	return skillSummariesToRecalled(combined)
}
