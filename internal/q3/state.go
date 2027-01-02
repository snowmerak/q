// Package q3 implements the local, single-user Q3 preview.
package q3

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unicode"

	"github.com/google/uuid"
	"github.com/snowmerak/q/v3/internal/fsutil"
	"github.com/snowmerak/q/v3/internal/workmedia"
	llm "github.com/snowmerak/q/v3/pkg/llm"
)

// State is owned by a single Q3 process holding the data directory lock.
// Alias is for local selection only. Never serialize State into a model prompt.
type State struct {
	Agents              []*Agent
	PendingAgentDeletes map[string][]string `json:",omitempty"`
	path                string
	store               *AgentStore
	owner               string
	version             uint64
}

// AgentStore coordinates independent workers under the process directory lock.
// Each worker owns one agent. An empty owner is only for appending a new agent.
type AgentStore struct {
	mu      sync.Mutex
	version uint64
}

func (w *AgentStore) Load(dir, owner string) (*State, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	s, err := Load(dir)
	if err != nil {
		return nil, err
	}
	s.store, s.owner, s.version = w, owner, w.version
	return s, nil
}

// Rebase only when another worker committed since this snapshot. Keep the
// worker's original Agent pointer: its loop still owns the session in it.
func (s *State) rebase() error {
	fresh, err := Load(filepath.Dir(s.path))
	if err != nil {
		return err
	}
	s.PendingAgentDeletes = fresh.PendingAgentDeletes
	if s.owner == "" {
		a := s.Agents[len(s.Agents)-1]
		if err := fresh.checkAlias(a.Alias); err != nil {
			return err
		}
		s.Agents = append(fresh.Agents, a)
		return nil
	}
	for i, a := range fresh.Agents {
		if a.ID == s.owner {
			fresh.Agents[i] = s.Lookup(s.owner)
			s.Agents = fresh.Agents
			return nil
		}
	}
	return errors.New("agent no longer exists")
}

type Agent struct {
	Discovered            map[string]string `json:",omitempty"`
	Usage                 []Metric
	Traffic               Traffic `json:",omitzero"`
	ID, Alias             string
	Models                AgentModels `json:",omitzero"`
	Sessions              []*Session
	Facts                 []Fact
	Docs                  map[string]Document
	Revisions             []Document
	Indexes               []string            `json:",omitempty"`
	PendingArchiveDeletes map[string][]string `json:",omitempty"`
	Learning              Learning
}

// Empty roles inherit the current application defaults, including for old agents.
type AgentModels struct {
	Chat, Review, Decisions string
}

func (s *State) SetModels(a *Agent, m AgentModels) error {
	for _, id := range []*string{&m.Chat, &m.Review, &m.Decisions} {
		*id = strings.TrimSpace(*id)
		if strings.ContainsAny(*id, "\r\n\x00") {
			return errors.New("모델 ID에 줄바꿈이나 널 문자를 사용할 수 없습니다")
		}
	}
	a.Models = m
	return s.Save()
}

type Session struct {
	Attachments    map[int][]workmedia.Attachment `json:",omitempty"`
	Execution      *executionTrace                `json:",omitempty"`
	Draft          *responseDraft                 `json:",omitempty"`
	Submitted      bool                           `json:",omitempty"`
	Work           WorkMemory                     `json:",omitzero"`
	Calibration    promptCalibration              `json:",omitzero"`
	RetainedSkills []int                          `json:",omitempty"`
	Usage          []Metric
	Window         Window
	Digest         Digest        `json:",omitzero"`
	Compactions    []Compaction  `json:",omitempty"`
	Prompt         *promptReplay `json:",omitempty"`
	ID, Project    string
	History        []llm.Message
	Objective      string
	Pending        bool
	Executing      string
	TurnID         string
	TurnIDs        []string `json:",omitempty"`
	LastOutcome    string
	OpenEvents     []Event
	Hints          []HintBatch
	ReadSkills     []string
	RecallIDs      []string
	MemoRecallIDs  []string `json:",omitempty"`
	Clarifications []string
	// History offsets distinguish actual answers from tool errors with identical text.
	AnsweredQuestions []int `json:",omitempty"`
}
type Fact struct {
	Scope, Key, Value, Source, TurnID string
	Active                            bool
	Explicit                          bool
}

func Load(dir string) (*State, error) {
	s := &State{path: filepath.Join(dir, "agents.json")}
	b, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(b, s); err != nil {
		return nil, err
	}
	ids := map[string]bool{}
	for _, a := range s.Agents {
		if a == nil || uuid.Validate(a.ID) != nil || ids[a.ID] || a.Docs == nil {
			return nil, errors.New("invalid agent state")
		}
		ids[a.ID] = true
		for _, session := range a.Sessions {
			if session == nil || uuid.Validate(session.ID) != nil || ids[session.ID] || !session.Digest.valid(session.History) {
				return nil, errors.New("invalid session state")
			}
			ids[session.ID] = true
		}
	}
	return s, nil
}

func (s *State) Save() error {
	if w := s.store; w != nil {
		w.mu.Lock()
		defer w.mu.Unlock()
		if s.version != w.version {
			if err := s.rebase(); err != nil {
				return err
			}
		}
	}
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if err := fsutil.WriteFileAtomic(s.path, b, 0600); err != nil {
		return err
	}
	if s.store != nil {
		s.store.version++
		s.version = s.store.version
	}
	return nil
}
func (s *State) Lookup(label string) *Agent {
	for _, a := range s.Agents {
		if a.ID == label || a.Alias == label {
			return a
		}
	}
	return nil
}
func (s *State) checkAlias(alias string) error {
	if alias == "" || len(alias) > 200 || strings.ContainsAny(alias, "\r\n") || uuid.Validate(alias) == nil || s.Lookup(alias) != nil {
		return errors.New("choose a unique, nonempty alias")
	}
	return nil
}
func (s *State) Rename(a *Agent, alias string) error {
	alias = strings.TrimSpace(alias)
	if err := s.checkAlias(alias); err != nil {
		return err
	}
	a.Alias = alias
	return s.Save()
}

// SetName records direct user input in the same profile as a chat correction.
// It does not create a conversation turn or an idle review.
func (s *State) SetName(a *Agent, name string) error {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 512 || strings.IndexFunc(name, unicode.IsControl) >= 0 || strings.ContainsAny(name, "\u2028\u2029") {
		return errors.New("이름은 512바이트 이내의 한 줄로 입력하세요")
	}
	if a.Profile("general")["name"] == name {
		return nil
	}
	if _, err := a.remember("general", "manual:"+uuid.NewString(), name, "name", name, name, true); err != nil {
		return err
	}
	return s.Save()
}

func (s *State) Create(alias string) (*Agent, error) {
	alias = strings.TrimSpace(alias)
	if err := s.checkAlias(alias); err != nil {
		return nil, err
	}
	a := &Agent{ID: uuid.NewString(), Alias: alias, Docs: map[string]Document{}}
	s.Agents = append(s.Agents, a)
	return a, s.Save()
}

func Project(path string) (string, error) {
	if path == "" {
		return "", nil
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	abs, err = filepath.EvalSymlinks(abs)
	if err != nil {
		return "", err
	}
	st, err := os.Stat(abs)
	if err != nil || !st.IsDir() {
		return "", errors.New("project must be an existing directory")
	}
	return abs, nil
}
func Scope(project string) string {
	if project == "" {
		return "general"
	}
	return uuid.NewSHA1(uuid.NameSpaceURL, []byte(project)).String()
}
func (a *Agent) Session(id, project string) (*Session, error) {
	if id != "" {
		for _, s := range a.Sessions {
			if s.ID != id {
				continue
			}
			if project != "" && project != s.Project {
				return nil, errors.New("session belongs to a different project")
			}
			current, err := Project(s.Project)
			if err != nil || current != s.Project {
				return nil, errors.New("session project changed or unavailable")
			}
			return s, nil
		}
		return nil, errors.New("no such session for this agent")
	}
	s := &Session{ID: uuid.NewString(), Project: project}
	a.Sessions = append(a.Sessions, s)
	return s, nil
}

func (a *Agent) Profile(scope string) map[string]string {
	profile := map[string]string{}
	for _, key := range []string{"general", scope} {
		for _, f := range a.Facts {
			if f.Active && f.Scope == key {
				profile[f.Key] = f.Value
			}
		}
	}
	return profile
}

func (s *Session) userEvidence(input string) string {
	if len(s.Clarifications) == 0 {
		return input
	}
	return input + "\n" + strings.Join(s.Clarifications, "\n")
}

// Evidence must come from the current user, never from tool output or a
// previous assistant answer. Independent turns corroborate inferred preferences.
func (a *Agent) Remember(s *Session, user, key, value, quote string, explicit bool) (string, error) {
	return a.remember(Scope(s.Project), s.TurnID, s.userEvidence(user), key, value, quote, explicit)
}

var memoryKeys = []string{"name", "address", "style", "relationship", "preference"}

const memoryKeyHelp = `Use exactly one of name (your name), address (what to call the user), style (reply tone), relationship, preference (the user's own lasting work preferences). For user-specified editing methods use key="preference". Never store your own strategy here. Do not invent keys or search skills for keys`

var errMemoryKey = errors.New("unknown memory key. " + memoryKeyHelp)

// Prepare the same fact for chat, settings and review without touching state.
func prepareFact(scope, turn, user, key, value, quote string, explicit bool) (Fact, error) {
	if !slices.Contains(memoryKeys, key) {
		return Fact{}, errMemoryKey
	}
	value = strings.TrimSpace(value)
	quote = strings.TrimSpace(quote)
	if value == "" || len(value) > 512 {
		return Fact{}, errors.New("remember.value must be nonempty and at most 512 UTF-8 bytes. Summarize only the lasting preference or identity")
	}
	if quote == "" || !strings.Contains(user, quote) {
		return Fact{}, errors.New("remember.quote must be copied verbatim from the current user message or their clarification. If there is no supporting quote, skip remember")
	}
	if key == "name" || key == "address" {
		if !explicit || !strings.Contains(quote, value) {
			return Fact{}, errors.New("name and address require basis=explicit and the exact value inside the user quote. Never guess a name")
		}
		scope = "general"
	}
	return Fact{Key: key, Value: value, Scope: scope, TurnID: turn, Source: quote, Active: explicit, Explicit: explicit}, nil
}

func (a *Agent) remember(scope, turn, user, key, value, quote string, explicit bool) (string, error) {
	f, err := prepareFact(scope, turn, user, key, value, quote, explicit)
	if err != nil {
		return "", err
	}
	return a.recordFact(f)
}

func (a *Agent) recordFact(f Fact) (string, error) {
	scope, key, turn, value := f.Scope, f.Key, f.TurnID, f.Value
	if !f.Explicit {
		for _, old := range a.Facts {
			if old.Scope == scope && old.Key == key && old.Active && old.Explicit {
				return "existing explicit preference preserved", nil
			}
		}
	}
	for i := len(a.Facts) - 1; i >= 0; i-- {
		prev := a.Facts[i]
		if prev.Scope != scope || prev.Key != key {
			continue
		}
		if prev.TurnID == turn && prev.Value == value {
			return "already recorded", nil
		}
		if prev.TurnID != turn && prev.Value == value {
			f.Active = true
		}
		break
	}
	if f.Active {
		for i, old := range a.Facts {
			if old.Scope == scope && old.Key == key {
				a.Facts[i].Active = false
			}
		}
	}
	a.Facts = append(a.Facts, f)
	if !f.Active {
		return "candidate only", nil
	}
	return "recorded", nil
}

func (a *Agent) Add(kind, scope, source, body string) int {
	parts := chunks(kind, scope, source, body)
	current := make(map[string]bool, len(parts))
	for i := range parts {
		d := &parts[i]
		d.ID = uuid.NewSHA1(uuid.MustParse(a.ID), []byte(fmt.Sprintf("%s\x00%s\x00%s\x00%d\x00%s", kind, scope, source, d.Offset, d.Text))).String()
		current[d.ID] = true
		if _, ok := a.Docs[d.ID]; !ok {
			a.Docs[d.ID] = *d
		}
	}
	if kind != "archive" {
		for id, d := range a.Docs {
			if d.Kind == kind && d.Scope == scope && d.Source == source && !current[id] {
				a.Revisions = append(a.Revisions, d)
				delete(a.Docs, id)
			}
		}
	}
	return len(parts)
}
