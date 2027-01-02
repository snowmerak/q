package q3

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	llm "github.com/snowmerak/q/v3/pkg/llm"
)

// DeleteSession edits a private agent snapshot. Commit it before contacting the index.
// The project may have moved since the last turn, so only match the stored ID.
func (a *Agent) DeleteSession(id string) error {
	i := slices.IndexFunc(a.Sessions, func(s *Session) bool { return s.ID == id })
	if id == "" || i < 0 {
		return errors.New("이 에이전트의 대화를 찾을 수 없습니다")
	}
	target := a.Sessions[i]
	a.Sessions = slices.Delete(a.Sessions, i, i+1)
	a.forgetEvidence(target)

	removed := map[string]bool{}
	drop := func(d Document) bool {
		if d.Kind != "archive" || !strings.HasPrefix(d.Source, id+"/") {
			return false
		}
		removed[d.ID] = true
		if d.Indexed != "" {
			if a.PendingArchiveDeletes == nil {
				a.PendingArchiveDeletes = map[string][]string{}
			}
			a.PendingArchiveDeletes[d.Indexed] = append(a.PendingArchiveDeletes[d.Indexed], d.ID)
		}
		return true
	}
	for key, d := range a.Docs {
		if drop(d) {
			delete(a.Docs, key)
		}
	}
	a.Revisions = slices.DeleteFunc(a.Revisions, drop)
	for _, s := range a.Sessions {
		// Prompt snapshots may also contain supporting quotes from the
		// deleted session. Rebuild with the surviving evidence on next use.
		s.Prompt = nil
		s.Calibration = promptCalibration{}
		s.forgetArchive(removed)
		if s.Digest.Through == 0 {
			s.RetainedSkills = nil
		}
	}
	return nil
}

// The original receipts only retained the last turn ID of a review. For older
// turns without an owner, attribute a quote only when unique to this session.
func (a *Agent) forgetEvidence(target *Session) {
	owners := map[string]string{}
	for _, s := range append(slices.Clone(a.Sessions), target) {
		owners[s.TurnID] = s.ID
		for _, turn := range s.TurnIDs {
			owners[turn] = s.ID
		}
		for _, e := range s.OpenEvents {
			owners[e.Turn] = s.ID
		}
	}
	for _, r := range a.Learning.History {
		if _, turn, ok := strings.Cut(r.ID, "/"); ok {
			owners[turn] = r.Session
		}
	}
	for _, r := range a.Learning.Queue {
		for _, e := range r.Events {
			owners[e.Turn] = r.Session
		}
	}
	delete(owners, "")
	fromTarget := func(turn, quote string) bool {
		if owner, ok := owners[turn]; ok {
			return owner == target.ID
		}
		if quote == "" || strings.HasPrefix(turn, "manual:") {
			return false
		}
		contains := func(s *Session) bool {
			questions := map[string]bool{}
			for _, m := range s.History {
				for _, call := range m.ToolCalls {
					questions[call.ID] = call.Function.Name == "ask_to_user"
				}
				if (m.Role == llm.RoleUser || m.Role == llm.RoleTool && questions[m.ToolCallID]) && strings.Contains(m.Content, quote) {
					return true
				}
			}
			return false
		}
		return contains(target) && !slices.ContainsFunc(a.Sessions, contains)
	}
	a.Learning.Queue = slices.DeleteFunc(a.Learning.Queue, func(r Review) bool { return r.Session == target.ID })
	a.Learning.History = slices.DeleteFunc(a.Learning.History, func(r Receipt) bool { return r.Session == target.ID })
	// Preserve positions referenced by pending FactCount and committed Evidence.
	for i, f := range a.Facts {
		if fromTarget(f.TurnID, f.Source) {
			if f.Active {
				a.Facts[i].Source = ""
				a.Facts[i].TurnID = ""
			} else {
				a.Facts[i] = Fact{}
			}
		}
	}
	if b := a.Learning.Books[Scope(target.Project)]; b != nil {
		for i, c := range b.Observations {
			if fromTarget(c.Turn, c.Quote) {
				b.Observations[i] = Claim{}
			}
		}
		for i, c := range b.Changes {
			if strings.HasPrefix(c.Job, target.ID+"/") {
				b.Changes[i].Job = ""
			}
		}
	}
}

// Tool replies can contain copies of fetched archive text. Remove those copies
// without splicing history or modifying the other conversation's messages.
func (s *Session) forgetArchive(removed map[string]bool) {
	if len(removed) == 0 {
		return
	}
	s.RecallIDs = slices.DeleteFunc(s.RecallIDs, func(id string) bool { return removed[id] })
	if slices.ContainsFunc(s.MemoRecallIDs, func(id string) bool { return removed[id] }) {
		s.Digest = Digest{}
		s.MemoRecallIDs = nil
	}
	calls := map[string]string{}
	for i, m := range s.History {
		for _, c := range m.ToolCalls {
			delete(calls, c.ID)
			switch c.Function.Name {
			case "get_archive_record", "get_archive_context":
				var args struct{ ID string }
				if json.Unmarshal([]byte(c.Function.Arguments), &args) == nil && removed[args.ID] {
					calls[c.ID] = "read"
				}
			case "search_archive":
				calls[c.ID] = "search"
			}
		}
		if m.Role != llm.RoleTool {
			continue
		}
		switch calls[m.ToolCallID] {
		case "read":
			s.History[i].Content = "Archive record deleted."
		case "search":
			var hits []json.RawMessage
			if json.Unmarshal([]byte(m.Content), &hits) != nil {
				continue
			}
			before := len(hits)
			hits = slices.DeleteFunc(hits, func(hit json.RawMessage) bool {
				var row struct{ ID string }
				return json.Unmarshal(hit, &row) == nil && removed[row.ID]
			})
			if len(hits) == before {
				continue
			}
			body, _ := json.Marshal(hits)
			s.History[i].Content = string(body)
		default:
			continue
		}
		if i < max(s.Digest.Through, s.Digest.Covered) {
			s.Digest = Digest{}
			s.MemoRecallIDs = nil
		}
	}
}

// Only retry against the index that accepted the original document. Both
// backends accept repeated deletes if the previous response was lost.
func (l *Library) FlushArchiveDeletes(ctx context.Context, a *Agent) error {
	if len(a.PendingArchiveDeletes) == 0 {
		return nil
	}
	if l == nil || l.search == nil {
		return errors.New("검색 서버 연결 대기 중")
	}
	s := l.search
	key := s.stamp()
	ids := a.PendingArchiveDeletes[key]
	for batch := range slices.Chunk(ids, 256) {
		if err := s.deleteArchive(ctx, a.ID, batch); err != nil {
			return err
		}
	}
	delete(a.PendingArchiveDeletes, key)
	return nil
}

func (s *Search) deleteArchive(ctx context.Context, agent string, ids []string) error {
	if agent == "" || len(ids) == 0 {
		return errors.New("missing archive selection")
	}
	return s.deleteMatching(ctx, agent, ids)
}

// A nil ID set is reserved for deleting an entire retired agent.
func (s *Search) deleteMatching(ctx context.Context, agent string, ids []string) error {
	if agent == "" {
		return errors.New("missing agent")
	}
	if s.cfg.Driver == "qdrant" {
		must := []object{{"key": "agent", "match": object{"value": agent}}}
		if ids != nil {
			must = append(must, object{"key": "kind", "match": object{"value": "archive"}}, object{"has_id": ids})
		}
		filter := object{"must": must}
		var out struct{ Result struct{ Status string } }
		if _, err := s.request(ctx, "POST", "/collections/"+s.name+"/points/delete?wait=true", object{"filter": filter}, &out); err != nil {
			return err
		}
		if out.Result.Status != "completed" {
			return errors.New("archive deletion not confirmed")
		}
		return nil
	}
	// Make newly indexed messages visible to the delete-by-query snapshot.
	path := "/" + s.name
	if _, err := s.request(ctx, "POST", path+"/_refresh", nil, nil); err != nil {
		return err
	}
	filters := []object{{"term": object{"agent": agent}}}
	if ids != nil {
		filters = append(filters, object{"term": object{"kind": "archive"}}, object{"ids": object{"values": ids}})
	}
	var out struct {
		Deleted  *int
		TimedOut bool `json:"timed_out"`
		Failures []json.RawMessage
	}
	if _, err := s.request(ctx, "POST", path+"/_delete_by_query?refresh=true", object{"query": object{"bool": object{"filter": filters}}}, &out); err != nil {
		return err
	}
	if out.Deleted == nil || out.TimedOut || len(out.Failures) > 0 {
		return errors.New("archive deletion incomplete")
	}
	return nil
}
