package task

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/snowmerak/q/v2/pkg/domain"
	"github.com/snowmerak/q/v2/pkg/memory"
	"github.com/snowmerak/q/v2/pkg/storage"
	"gopkg.in/yaml.v3"
)

const SkillEntityType = "skill"

const maxSkillResourceBytes = 1 << 20
const defaultSkillResourcePath = "SKILL.md"

type SkillEmbedder interface {
	EmbedDocument(ctx context.Context, text string) (model string, dim int, vector []float32, err error)
	EmbedQuery(ctx context.Context, text string) ([]float32, error)
}

type SkillSummary struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Path        string `json:"path"`
}

type SkillHit struct {
	SkillSummary
	Score float64 `json:"score,omitempty"`
}

type syncedSkillEntry struct {
	docID     string
	name      string
	desc      string
	path      string
	modUnixNS int64
	size      int64
	embedded  bool
}

type SkillStore struct {
	dirs       []string
	search     storage.SearchIndex
	embedderFn func() SkillEmbedder

	syncMu sync.Mutex
	synced map[string]map[string]syncedSkillEntry
}

func NewSkillStore(dirs ...string) *SkillStore {
	return &SkillStore{dirs: dedupSkillDirs(dirs)}
}

func NewIndexedSkillStore(search storage.SearchIndex, embedderFn func() SkillEmbedder, dirs ...string) *SkillStore {
	return &SkillStore{
		dirs:       dedupSkillDirs(dirs),
		search:     search,
		embedderFn: embedderFn,
	}
}

// DefaultGlobalSkillDirs returns global Agent Skill roots in precedence order:
// `<dataDir>/skills` (e.g. ~/.q/skills) followed by `~/.agents/skills`.
func DefaultGlobalSkillDirs(dataDir string) []string {
	var dirs []string
	if clean := strings.TrimSpace(dataDir); clean != "" {
		dirs = append(dirs, filepath.Join(filepath.Clean(clean), "skills"))
	}
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		dirs = append(dirs, filepath.Join(filepath.Clean(home), ".agents", "skills"))
	}
	return dedupSkillDirs(dirs)
}

func normalizedDirKey(dir string) string {
	clean := filepath.Clean(strings.TrimSpace(dir))
	if abs, err := filepath.Abs(clean); err == nil {
		clean = abs
	}
	if runtime.GOOS == "windows" {
		clean = strings.ToLower(clean)
	}
	return clean
}

func samePath(a, b string) bool {
	return normalizedDirKey(a) == normalizedDirKey(b)
}

func dedupSkillDirs(dirs []string) []string {
	seen := make(map[string]struct{}, len(dirs))
	out := make([]string, 0, len(dirs))
	for _, d := range dirs {
		d = strings.TrimSpace(d)
		if d == "" {
			continue
		}
		clean := filepath.Clean(d)
		key := normalizedDirKey(clean)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, clean)
	}
	return out
}

func findGitRepoRoot(dir string) string {
	cur := filepath.Clean(strings.TrimSpace(dir))
	if cur == "" {
		return ""
	}
	if abs, err := filepath.Abs(cur); err == nil {
		cur = abs
	}
	for {
		if _, err := os.Stat(filepath.Join(cur, ".git")); err == nil {
			return cur
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return ""
		}
		cur = parent
	}
}

func skillDirsForWorkDir(baseDirs []string, workDir string) []string {
	workDir = strings.TrimSpace(workDir)
	if workDir == "" {
		return dedupSkillDirs(baseDirs)
	}
	cleanWork := filepath.Clean(workDir)
	dirs := make([]string, 0, 4+len(baseDirs))
	dirs = append(dirs,
		filepath.Join(cleanWork, ".q", "skills"),
		filepath.Join(cleanWork, ".agents", "skills"),
	)
	if repoRoot := findGitRepoRoot(cleanWork); repoRoot != "" && !samePath(repoRoot, cleanWork) {
		dirs = append(dirs,
			filepath.Join(repoRoot, ".q", "skills"),
			filepath.Join(repoRoot, ".agents", "skills"),
		)
	}
	dirs = append(dirs, baseDirs...)
	return dedupSkillDirs(dirs)
}

func isSkillDirEntry(root string, e os.DirEntry) bool {
	if e.IsDir() {
		return true
	}
	if e.Type().IsRegular() {
		return false
	}
	info, err := os.Stat(filepath.Join(root, e.Name()))
	return err == nil && info.IsDir()
}

func (s *SkillStore) ListSkills() []SkillSummary {
	return s.ListSkillsForWorkDir("")
}

func (s *SkillStore) ListSkillsForWorkDir(workDir string) []SkillSummary {
	if s == nil {
		return []SkillSummary{}
	}
	seen := make(map[string]struct{})
	var out []SkillSummary
	for _, root := range skillDirsForWorkDir(s.dirs, workDir) {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !isSkillDirEntry(root, e) {
				continue
			}
			skillPath := filepath.Join(root, e.Name(), "SKILL.md")
			raw, err := readSkillResource(filepath.Dir(skillPath), defaultSkillResourcePath)
			if err != nil {
				continue
			}
			name, desc := parseSkillFrontmatter(raw, e.Name())
			key := strings.ToLower(name)
			if _, dup := seen[key]; dup {
				continue
			}
			seen[key] = struct{}{}
			out = append(out, SkillSummary{
				Name:        name,
				Description: desc,
				Path:        skillPath,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	if out == nil {
		out = []SkillSummary{}
	}
	return out
}

func (s *SkillStore) GetSkill(name string) (SkillSummary, string, error) {
	return s.GetSkillForWorkDir("", name)
}

func (s *SkillStore) GetSkillForWorkDir(workDir, name string) (SkillSummary, string, error) {
	sk, content, _, err := s.GetSkillResourceForWorkDir(workDir, name, defaultSkillResourcePath)
	return sk, content, err
}

// NormalizeSkillResourcePath returns the slash-separated path within a skill directory.
func NormalizeSkillResourcePath(rel string) (string, error) {
	rel = strings.TrimSpace(rel)
	if rel == "" || rel == "." {
		return defaultSkillResourcePath, nil
	}
	norm := strings.ReplaceAll(rel, `\`, "/")
	clean := path.Clean(norm)
	if strings.ContainsRune(norm, 0) || strings.HasPrefix(norm, "/") || filepath.IsAbs(rel) ||
		(len(norm) >= 2 && norm[1] == ':') || (len(clean) >= 2 && clean[1] == ':') ||
		clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("invalid skill resource path %q", rel)
	}
	return clean, nil
}

func (s *SkillStore) GetSkillResourceForWorkDir(workDir, name, relPath string) (SkillSummary, string, string, error) {
	cleanedPath, err := NormalizeSkillResourcePath(relPath)
	if err != nil {
		return SkillSummary{}, "", "", err
	}
	name = strings.TrimSpace(name)
	for _, sk := range s.ListSkillsForWorkDir(workDir) {
		if strings.EqualFold(sk.Name, name) {
			content, err := readSkillResource(filepath.Dir(sk.Path), cleanedPath)
			if err != nil {
				return SkillSummary{}, "", "", err
			}
			return sk, content, cleanedPath, nil
		}
	}
	return SkillSummary{}, "", "", fmt.Errorf("skill %q not found", name)
}

func readSkillResource(skillDir, cleanedPath string) (string, error) {
	root, err := os.OpenRoot(skillDir)
	if err != nil {
		return "", fmt.Errorf("open skill directory: %w", err)
	}
	defer root.Close()
	return readRootedSkillFile(root, filepath.FromSlash(cleanedPath))
}

func readRootedSkillFile(root *os.Root, rel string) (string, error) {
	// Keep the actual open confined if links change after resolution.
	info, err := root.Stat(rel)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() > maxSkillResourceBytes {
		return "", fmt.Errorf("skill resource %q must be a regular file of at most %d bytes", rel, maxSkillResourceBytes)
	}
	f, err := root.Open(rel)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err = f.Stat()
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() > maxSkillResourceBytes {
		return "", fmt.Errorf("skill resource %q must be a regular file of at most %d bytes", rel, maxSkillResourceBytes)
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxSkillResourceBytes+1))
	if err != nil {
		return "", err
	}
	if len(raw) > maxSkillResourceBytes || !utf8.Valid(raw) {
		return "", fmt.Errorf("skill resource %q must be valid UTF-8 of at most %d bytes", rel, maxSkillResourceBytes)
	}
	return string(raw), nil
}

func (s *SkillStore) currentEmbedder() SkillEmbedder {
	if s == nil || s.embedderFn == nil {
		return nil
	}
	return s.embedderFn()
}

func skillScopeForDir(dir string) string {
	return "skill_root:" + normalizedDirKey(dir)
}

func skillDocID(rootDir, skillName string) string {
	sum := sha256.Sum256([]byte(normalizedDirKey(rootDir) + "\x00" + strings.ToLower(strings.TrimSpace(skillName))))
	return hex.EncodeToString(sum[:16])
}

func truncateSkillRunes(s string, maxRunes int) string {
	if maxRunes <= 0 || utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	r := []rune(s)
	return string(r[:maxRunes])
}

func buildSkillIndexText(name, desc, body string) string {
	spacedName := strings.NewReplacer("-", " ", "_", " ").Replace(name)
	header := strings.TrimSpace(name + " " + spacedName)
	desc = strings.TrimSpace(desc)
	body = strings.TrimSpace(truncateSkillRunes(strings.TrimSpace(body), 1500))

	var b strings.Builder
	if header != "" {
		b.WriteString(header)
		b.WriteByte('\n')
		b.WriteString(header)
		b.WriteByte('\n')
	}
	if desc != "" {
		b.WriteString(desc)
		b.WriteByte('\n')
		b.WriteString(desc)
		b.WriteByte('\n')
	}
	if body != "" {
		b.WriteString(body)
	}
	return strings.TrimSpace(b.String())
}

func parseSkillFrontmatter(raw, fallbackName string) (name, desc string) {
	name, desc, _ = parseSkillDocument(raw, fallbackName)
	return name, desc
}

func parseSkillDocument(raw, fallbackName string) (name, desc, body string) {
	name = fallbackName
	norm := strings.ReplaceAll(raw, "\r\n", "\n")
	if !strings.HasPrefix(norm, "---\n") {
		return name, desc, strings.TrimSpace(norm)
	}
	rest := norm[4:]
	idx := strings.Index(rest, "\n---")
	if idx == -1 {
		return name, desc, strings.TrimSpace(norm)
	}
	var fm struct {
		Name        string `yaml:"name"`
		Description string `yaml:"description"`
	}
	if yaml.Unmarshal([]byte(rest[:idx]), &fm) == nil {
		if strings.TrimSpace(fm.Name) != "" {
			name = strings.TrimSpace(fm.Name)
		}
		desc = strings.TrimSpace(fm.Description)
	}
	after := rest[idx+4:]
	after = strings.TrimPrefix(after, "\n")
	return name, desc, strings.TrimSpace(after)
}

func (s *SkillStore) ResetSyncCache() {
	if s == nil {
		return
	}
	s.syncMu.Lock()
	s.synced = nil
	s.syncMu.Unlock()
}

func (s *SkillStore) SyncGlobal(ctx context.Context) error {
	if s == nil || s.search == nil {
		return nil
	}
	return s.syncRoots(ctx, skillDirsForWorkDir(s.dirs, ""))
}

func (s *SkillStore) syncRoots(ctx context.Context, roots []string) error {
	if s == nil || s.search == nil {
		return nil
	}
	emb := s.currentEmbedder()
	wantEmb := emb != nil

	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	if s.synced == nil {
		s.synced = make(map[string]map[string]syncedSkillEntry)
	}

	var toUpsert []storage.SearchDocument
	var toDelete []string

	for _, root := range roots {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		rootKey := normalizedDirKey(root)
		prevMap := s.synced[rootKey]
		nextMap := make(map[string]syncedSkillEntry)
		scope := skillScopeForDir(root)

		entries, err := os.ReadDir(root)
		if err != nil {
			for docID := range prevMap {
				toDelete = append(toDelete, docID)
			}
			delete(s.synced, rootKey)
			continue
		}

		for _, e := range entries {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if !isSkillDirEntry(root, e) {
				continue
			}
			skillPath := filepath.Join(root, e.Name(), "SKILL.md")
			info, err := os.Stat(skillPath)
			if err != nil || info.IsDir() {
				continue
			}
			modNS := info.ModTime().UnixNano()
			size := info.Size()

			// Fast path: check if cached entry matching this path & stat is still valid.
			var matchedPrev *syncedSkillEntry
			for _, prev := range prevMap {
				if prev.path == skillPath && prev.modUnixNS == modNS && prev.size == size && prev.embedded == wantEmb {
					p := prev
					matchedPrev = &p
					break
				}
			}
			if matchedPrev != nil {
				nextMap[matchedPrev.docID] = *matchedPrev
				continue
			}

			raw, err := os.ReadFile(skillPath)
			if err != nil {
				continue
			}
			name, desc, body := parseSkillDocument(string(raw), e.Name())
			docID := skillDocID(root, name)
			entry := syncedSkillEntry{
				docID:     docID,
				name:      name,
				desc:      desc,
				path:      skillPath,
				modUnixNS: modNS,
				size:      size,
				embedded:  wantEmb,
			}
			indexText := buildSkillIndexText(name, desc, body)
			var vec []float32
			if emb != nil && indexText != "" {
				if _, _, v, embErr := emb.EmbedDocument(ctx, indexText); embErr == nil && len(v) > 0 {
					vec = v
				} else {
					entry.embedded = false
				}
			}
			nextMap[docID] = entry
			toUpsert = append(toUpsert, storage.SearchDocument{
				ID:         docID,
				EntityType: SkillEntityType,
				Scope:      scope,
				Text:       indexText,
				OccurredAt: modNS / int64(time.Millisecond),
				Revision:   modNS,
				Vector:     vec,
			})
		}

		for docID := range prevMap {
			if _, stillPresent := nextMap[docID]; !stillPresent {
				toDelete = append(toDelete, docID)
			}
		}
		if len(nextMap) == 0 {
			delete(s.synced, rootKey)
		} else {
			s.synced[rootKey] = nextMap
		}
	}

	if len(toUpsert) > 0 {
		if err := s.search.UpsertBatch(ctx, toUpsert); err != nil {
			return err
		}
	}
	for _, docID := range toDelete {
		if err := s.search.Delete(ctx, SkillEntityType, docID); err != nil {
			return err
		}
	}
	return nil
}

func (s *SkillStore) CollectGlobalDocs(ctx context.Context) []storage.SearchDocument {
	if s == nil {
		return nil
	}
	emb := s.currentEmbedder()
	var docs []storage.SearchDocument
	for _, root := range skillDirsForWorkDir(s.dirs, "") {
		if ctx.Err() != nil {
			return docs
		}
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		scope := skillScopeForDir(root)
		for _, e := range entries {
			if ctx.Err() != nil {
				return docs
			}
			if !isSkillDirEntry(root, e) {
				continue
			}
			skillPath := filepath.Join(root, e.Name(), "SKILL.md")
			info, err := os.Stat(skillPath)
			if err != nil || info.IsDir() {
				continue
			}
			raw, err := os.ReadFile(skillPath)
			if err != nil {
				continue
			}
			name, desc, body := parseSkillDocument(string(raw), e.Name())
			indexText := buildSkillIndexText(name, desc, body)
			var vec []float32
			if emb != nil && indexText != "" {
				if _, _, v, embErr := emb.EmbedDocument(ctx, indexText); embErr == nil && len(v) > 0 {
					vec = v
				}
			}
			modNS := info.ModTime().UnixNano()
			docs = append(docs, storage.SearchDocument{
				ID:         skillDocID(root, name),
				EntityType: SkillEntityType,
				Scope:      scope,
				Text:       indexText,
				OccurredAt: modNS / int64(time.Millisecond),
				Revision:   modNS,
				Vector:     vec,
			})
		}
	}
	return docs
}

func (s *SkillStore) SearchSkills(ctx context.Context, workDir, query string, limit int) []SkillHit {
	if s == nil {
		return []SkillHit{}
	}
	q := strings.TrimSpace(query)
	if q == "" {
		all := s.ListSkillsForWorkDir(workDir)
		if limit > 0 && len(all) > limit {
			all = all[:limit]
		}
		hits := make([]SkillHit, len(all))
		for i, sk := range all {
			hits[i] = SkillHit{SkillSummary: sk}
		}
		return hits
	}

	roots := skillDirsForWorkDir(s.dirs, workDir)
	seenNames := make(map[string]struct{})
	activeList := make([]SkillSummary, 0)
	activeByDocID := make(map[string]SkillSummary)
	scopes := make([]string, 0, len(roots))
	for _, root := range roots {
		scopes = append(scopes, skillScopeForDir(root))
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !isSkillDirEntry(root, e) {
				continue
			}
			skillPath := filepath.Join(root, e.Name(), "SKILL.md")
			raw, err := os.ReadFile(skillPath)
			if err != nil {
				continue
			}
			name, desc := parseSkillFrontmatter(string(raw), e.Name())
			key := strings.ToLower(name)
			if _, dup := seenNames[key]; dup {
				continue
			}
			seenNames[key] = struct{}{}
			sk := SkillSummary{
				Name:        name,
				Description: desc,
				Path:        skillPath,
			}
			activeList = append(activeList, sk)
			activeByDocID[skillDocID(root, name)] = sk
		}
	}
	if len(activeList) == 0 {
		return []SkillHit{}
	}

	byName := make(map[string]SkillHit)
	if s.search != nil {
		_ = s.syncRoots(ctx, roots)

		mode := "lexical"
		var vec []float32
		if emb := s.currentEmbedder(); emb != nil {
			if v, err := emb.EmbedQuery(ctx, q); err == nil && len(v) > 0 {
				vec = v
				mode = "hybrid"
			}
		}
		searchLimit := 24
		if limit > 0 && limit*3 > searchLimit {
			searchLimit = limit * 3
		}
		hits, err := s.search.Search(ctx, storage.SearchQuery{
			Text:        q,
			Vector:      vec,
			Mode:        mode,
			EntityTypes: []string{SkillEntityType},
			Scopes:      scopes,
			Limit:       searchLimit,
		})
		if err == nil {
			for _, h := range hits {
				sk, ok := activeByDocID[h.ID]
				if !ok {
					continue
				}
				key := strings.ToLower(sk.Name)
				prev, exists := byName[key]
				if !exists || h.Score > prev.Score {
					byName[key] = SkillHit{SkillSummary: sk, Score: h.Score}
				}
			}
		}
	}

	needle := strings.ToLower(q)
	if limit <= 0 || len(byName) < limit {
		for _, sk := range activeList {
			key := strings.ToLower(sk.Name)
			if _, exists := byName[key]; exists {
				continue
			}
			if matchesSkillQuery(sk, needle) {
				byName[key] = SkillHit{SkillSummary: sk, Score: 0.001}
			}
		}
	}

	out := make([]SkillHit, 0, len(byName))
	for _, h := range byName {
		out = append(out, h)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].Name < out[j].Name
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

func resolveArchiveRoomTitle(ctx context.Context, rdb storage.RDBStore, cache map[string]string, roomID string) string {
	if roomID == "" {
		return ""
	}
	if title, ok := cache[roomID]; ok {
		return title
	}
	title := "Another Room"
	if rm, err := rdb.Rooms().Get(ctx, roomID); err == nil && strings.TrimSpace(rm.Title) != "" {
		title = strings.TrimSpace(rm.Title)
	}
	cache[roomID] = title
	return title
}

func registerArchiveAndSkillTools(
	r *Registry,
	rdb storage.RDBStore,
	search storage.SearchIndex,
	embedderFn func() memory.QueryEmbedder,
	skills *SkillStore,
) {
	r.register(ToolSpec{
		Name:        "search_archive",
		Description: "Search past dialogue/memories across rooms this character observed (strictly observer-isolated) and indexed knowledge documents.",
		Source:      domain.ToolSourceBuiltin,
		Risk:        RiskRead,
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"query":        map[string]any{"type": "string"},
				"entity_types": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"scopes":       map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"limit":        map[string]any{"type": "integer"},
			},
			"required": []string{"query"},
		},
		Handler: func(ctx context.Context, call CallContext, argsJSON string) (ToolOutput, error) {
			if search == nil || rdb == nil {
				return ToolOutput{Content: "archive search unavailable", IsError: true}, nil
			}
			var args struct {
				Query       string   `json:"query"`
				EntityTypes []string `json:"entity_types"`
				Scopes      []string `json:"scopes"`
				Limit       int      `json:"limit"`
			}
			if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
				return ToolOutput{Content: "invalid args: " + err.Error(), IsError: true}, nil
			}
			if args.Limit <= 0 || args.Limit > 20 {
				args.Limit = 10
			}
			if len(args.EntityTypes) == 0 {
				args.EntityTypes = []string{"memory", "message", "knowledge_chunk"}
			}

			var observerTypes []string
			includeKnowledge := false
			for _, et := range args.EntityTypes {
				switch et {
				case "memory", "message":
					observerTypes = append(observerTypes, et)
				case "knowledge_chunk":
					includeKnowledge = true
				}
			}

			mode := "lexical"
			var vec []float32
			if embedderFn != nil && strings.TrimSpace(args.Query) != "" {
				if emb := embedderFn(); emb != nil {
					if v, err := emb.EmbedQuery(ctx, args.Query); err == nil && len(v) > 0 {
						vec = v
						mode = "hybrid"
					}
				}
			}

			var hits []storage.SearchHit
			if len(observerTypes) > 0 {
				obsHits, err := search.Search(ctx, storage.SearchQuery{
					Text:        args.Query,
					Vector:      vec,
					Mode:        mode,
					EntityTypes: observerTypes,
					Scopes:      args.Scopes,
					ObserverID:  call.ActorID,
					Limit:       args.Limit,
				})
				if err != nil {
					return ToolOutput{Content: err.Error(), IsError: true}, nil
				}
				hits = append(hits, obsHits...)
			}
			if includeKnowledge {
				kLimit := args.Limit
				if len(args.Scopes) == 0 && kLimit < 24 {
					kLimit = max(args.Limit*3, 16)
				}
				kHits, err := search.Search(ctx, storage.SearchQuery{
					Text:        args.Query,
					Vector:      vec,
					Mode:        mode,
					EntityTypes: []string{"knowledge_chunk"},
					Scopes:      args.Scopes,
					Limit:       kLimit,
				})
				if err != nil {
					return ToolOutput{Content: err.Error(), IsError: true}, nil
				}
				hits = append(hits, kHits...)
			}

			type viewHit struct {
				ID         string  `json:"id"`
				EntityType string  `json:"entity_type"`
				RoomID     string  `json:"room_id,omitempty"`
				RoomTitle  string  `json:"room_title,omitempty"`
				Score      float64 `json:"score"`
				Preview    string  `json:"preview"`
			}
			roomTitles := make(map[string]string)
			results := make([]viewHit, 0, len(hits))
			for _, h := range hits {
				var preview, roomID, roomTitle string
				switch h.EntityType {
				case "memory":
					m, err := rdb.Memories().GetMemory(ctx, h.ID)
					if err != nil || m.Status != domain.MemoryStatusActive || (m.OwnerID != "" && m.OwnerID != call.ActorID) || !slices.Contains(m.ObservedBy, call.ActorID) {
						continue
					}
					roomID = m.RoomID
					if m.RoomID != "" && m.RoomID != call.RoomID {
						roomTitle = resolveArchiveRoomTitle(ctx, rdb, roomTitles, m.RoomID)
						preview = fmt.Sprintf("[Room: %s] %s", roomTitle, m.Content)
					} else {
						preview = m.Content
					}
				case "message":
					m, err := rdb.Messages().Get(ctx, h.ID)
					if err != nil || m.Role == domain.MessageRoleSystem || !m.ObservedByActor(call.ActorID) {
						continue
					}
					roomID = m.RoomID
					if m.RoomID != "" && m.RoomID != call.RoomID {
						roomTitle = resolveArchiveRoomTitle(ctx, rdb, roomTitles, m.RoomID)
						preview = fmt.Sprintf("[Room: %s | %s] %s", roomTitle, m.AuthorName, m.Content)
					} else {
						preview = fmt.Sprintf("[%s] %s", m.AuthorName, m.Content)
					}
				case "knowledge_chunk":
					ch, err := rdb.Knowledge().GetChunk(ctx, h.ID)
					if err != nil {
						continue
					}
					doc, err := rdb.Knowledge().GetDoc(ctx, ch.DocID)
					if err != nil || doc.Status != domain.KnowledgeStatusActive || ch.DocRevision != doc.Revision {
						continue
					}
					if !memory.KnowledgeScopeVisible(doc.Scope, call.RoomID, call.ActorID) {
						continue
					}
					preview = fmt.Sprintf("[%s] %s", doc.Title, ch.Text)
				}
				results = append(results, viewHit{
					ID:         h.ID,
					EntityType: h.EntityType,
					RoomID:     roomID,
					RoomTitle:  roomTitle,
					Score:      h.Score,
					Preview:    preview,
				})
			}
			sort.Slice(results, func(i, j int) bool {
				if results[i].Score == results[j].Score {
					return results[i].ID < results[j].ID
				}
				return results[i].Score > results[j].Score
			})
			if len(results) > args.Limit {
				results = results[:args.Limit]
			}
			out, _ := json.MarshalIndent(results, "", "  ")
			return ToolOutput{Content: string(out)}, nil
		},
	})

	r.register(ToolSpec{
		Name:        "get_archive_record",
		Description: "Fetch a full message, memory, or knowledge chunk record by entity_type and id (respecting observer isolation).",
		Source:      domain.ToolSourceBuiltin,
		Risk:        RiskRead,
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"entity_type": map[string]any{"type": "string", "enum": []string{"memory", "message", "knowledge_chunk"}},
				"id":          map[string]any{"type": "string"},
			},
			"required": []string{"entity_type", "id"},
		},
		Handler: func(ctx context.Context, call CallContext, argsJSON string) (ToolOutput, error) {
			if rdb == nil {
				return ToolOutput{Content: "archive store unavailable", IsError: true}, nil
			}
			var args struct {
				EntityType string `json:"entity_type"`
				ID         string `json:"id"`
			}
			if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
				return ToolOutput{Content: "invalid args: " + err.Error(), IsError: true}, nil
			}
			switch args.EntityType {
			case "memory":
				m, err := rdb.Memories().GetMemory(ctx, args.ID)
				if err != nil {
					return ToolOutput{Content: err.Error(), IsError: true}, nil
				}
				if m.Status != domain.MemoryStatusActive || (m.OwnerID != "" && m.OwnerID != call.ActorID) || !slices.Contains(m.ObservedBy, call.ActorID) {
					return ToolOutput{Content: "record not visible to actor", IsError: true}, nil
				}
				out, _ := json.MarshalIndent(m, "", "  ")
				return ToolOutput{Content: string(out)}, nil
			case "message":
				m, err := rdb.Messages().Get(ctx, args.ID)
				if err != nil {
					return ToolOutput{Content: err.Error(), IsError: true}, nil
				}
				if m.Role == domain.MessageRoleSystem || !m.ObservedByActor(call.ActorID) {
					return ToolOutput{Content: "record not visible to actor", IsError: true}, nil
				}
				out, _ := json.MarshalIndent(m, "", "  ")
				return ToolOutput{Content: string(out)}, nil
			case "knowledge_chunk":
				ch, err := rdb.Knowledge().GetChunk(ctx, args.ID)
				if err != nil {
					return ToolOutput{Content: err.Error(), IsError: true}, nil
				}
				doc, err := rdb.Knowledge().GetDoc(ctx, ch.DocID)
				if err != nil || doc.Status != domain.KnowledgeStatusActive || ch.DocRevision != doc.Revision {
					return ToolOutput{Content: "knowledge doc inactive or not found", IsError: true}, nil
				}
				if !memory.KnowledgeScopeVisible(doc.Scope, call.RoomID, call.ActorID) {
					return ToolOutput{Content: "knowledge doc not visible in current scope", IsError: true}, nil
				}
				out, _ := json.MarshalIndent(map[string]any{"doc": doc, "chunk": ch}, "", "  ")
				return ToolOutput{Content: string(out)}, nil
			default:
				return ToolOutput{Content: "unsupported entity_type: " + args.EntityType, IsError: true}, nil
			}
		},
	})

	r.register(ToolSpec{
		Name:        "search_skills",
		Description: "Search available global (~/.agents/skills, ~/.q/skills) and workspace (.agents/skills, .q/skills) Agent Skills by keyword; call get_skill to read the full SKILL.md.",
		Source:      domain.ToolSourceBuiltin,
		Risk:        RiskRead,
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"query": map[string]any{"type": "string"},
				"limit": map[string]any{"type": "integer"},
			},
		},
		Handler: func(ctx context.Context, call CallContext, argsJSON string) (ToolOutput, error) {
			if skills == nil {
				return ToolOutput{Content: "skills store unavailable", IsError: true}, nil
			}
			var args struct {
				Query string `json:"query"`
				Limit int    `json:"limit"`
			}
			_ = json.Unmarshal([]byte(argsJSON), &args)
			limit := args.Limit
			if limit <= 0 && strings.TrimSpace(args.Query) != "" {
				limit = 12
			}
			matched := skills.SearchSkills(ctx, call.WorkDir, args.Query, limit)
			out, _ := json.MarshalIndent(matched, "", "  ")
			return ToolOutput{Content: string(out)}, nil
		},
	})

	r.register(ToolSpec{
		Name:        "get_skill",
		Description: "Read SKILL.md or a text resource for an Agent Skill by name.",
		Source:      domain.ToolSourceBuiltin,
		Risk:        RiskRead,
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"name": map[string]any{"type": "string"},
				"path": map[string]any{"type": "string", "description": "Optional relative path inside the skill directory (default: SKILL.md, e.g. references/guide.md)"},
			},
			"required": []string{"name"},
		},
		Handler: func(_ context.Context, call CallContext, argsJSON string) (ToolOutput, error) {
			if skills == nil {
				return ToolOutput{Content: "skills store unavailable", IsError: true}, nil
			}
			var args struct {
				Name string `json:"name"`
				Path string `json:"path"`
			}
			if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
				return ToolOutput{Content: "invalid args: " + err.Error(), IsError: true}, nil
			}
			_, content, _, err := skills.GetSkillResourceForWorkDir(call.WorkDir, args.Name, args.Path)
			if err != nil {
				return ToolOutput{Content: err.Error(), IsError: true}, nil
			}
			return ToolOutput{Content: content}, nil
		},
	})
}

func matchesSkillQuery(sk SkillSummary, needle string) bool {
	if needle == "" {
		return true
	}
	haystack := strings.ToLower(sk.Name + " " + sk.Description)
	if strings.Contains(haystack, needle) {
		return true
	}
	tokens := strings.Fields(needle)
	if len(tokens) <= 1 {
		return false
	}
	for _, tok := range tokens {
		if !strings.Contains(haystack, tok) {
			return false
		}
	}
	return true
}
