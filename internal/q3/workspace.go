package q3

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/snowmerak/q/v3/internal/agentinstructions"
	"github.com/snowmerak/q/v3/internal/qignore"
	llm "github.com/snowmerak/q/v3/pkg/llm"
)

// Rules live only for the current turn. Reload them on resume and keep them
// separate from conversation history, summaries, and reflection evidence.
func (l *Loop) loadGuidance() {
	l.guidance = nil
	l.loader = nil
	if l.Session.Project == "" {
		return
	}
	l.loader = agentinstructions.New(l.Session.Project, nil)
	l.guidance = l.loader.Root()
}
func (l *Loop) newRules(calls []llm.ToolCall) bool {
	if l.loader == nil {
		return false
	}
	rules := l.loader.ForToolCalls(calls)
	l.guidance = append(l.guidance, rules...)
	return len(rules) > 0
}

func readResource(root, rel string) (string, error) {
	if !filepath.IsLocal(rel) {
		return "", errors.New("invalid skill path")
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return "", err
	}
	defer func() { _ = dir.Close() }()
	info, err := dir.Lstat(rel)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return "", errors.New("expected a regular skill file up to 1 MiB")
	}
	f, err := dir.Open(rel)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, (1<<20)+1))
	if err != nil || len(data) > 1<<20 || !utf8.Valid(data) || strings.ContainsRune(string(data), 0) {
		return "", errors.New("invalid skill text")
	}
	return string(data), nil
}

func skillRoots(dir, project string) []string {
	var roots []string
	if home, err := os.UserHomeDir(); err == nil {
		roots = append(roots, filepath.Join(home, ".agents", "skills"))
	}
	if dir != "" {
		roots = append(roots, filepath.Join(dir, "skills"))
	}
	if project != "" {
		for d := project; ; d = filepath.Dir(d) {
			if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
				if project != d {
					roots = append(roots, filepath.Join(d, ".agents", "skills"))
				}
				break
			}
			if filepath.Dir(d) == d {
				break
			}
		}
		roots = append(roots, filepath.Join(project, ".agents", "skills"), filepath.Join(project, ".q3", "skills"))
	}
	return roots
}
func (l *Loop) discover(ctx context.Context) error {
	a, s := l.Agent, l.Session
	scope := Scope(s.Project)
	if !l.AutoSkills && len(a.Discovered) == 0 {
		return nil
	}
	roots := skillRoots(l.Dir, s.Project)
	general := len(skillRoots(l.Dir, ""))
	type key struct{ scope, name string }
	type file struct{ path, body string }
	found := map[key]file{}
	if l.AutoSkills {
		for i, root := range roots {
			local := "general"
			if i >= general {
				local = scope
			}
			base := filepath.Dir(filepath.Dir(root))
			ignore := qignore.Load(base)
			entries, err := os.ReadDir(root)
			if err != nil {
				if os.IsNotExist(err) {
					continue
				}
				return err
			}
			for _, entry := range entries {
				if err := ctx.Err(); err != nil {
					return err
				}
				if !entry.IsDir() {
					continue
				}
				path := filepath.Join(root, entry.Name(), "SKILL.md")
				if ignore.Ignored(path, false) {
					continue
				}
				real, err := filepath.EvalSymlinks(path)
				if err != nil || real != path {
					continue
				}
				body, err := readResource(root, filepath.Join(entry.Name(), "SKILL.md"))
				if err != nil || strings.TrimSpace(body) == "" {
					continue
				}
				meta := skillMetadata(Document{Source: path, Text: body})
				found[key{local, strings.ToLower(meta.Name)}] = file{path, body}
			}
		}
	}
	previous := map[string]map[int]string{}
	for _, d := range a.Docs {
		if d.Kind != "skill" {
			continue
		}
		id := d.Scope + "\x00" + d.Source
		if previous[id] == nil {
			previous[id] = map[int]string{}
		}
		previous[id][d.Offset] = d.Text
	}
	next := map[string]string{}
	for k, f := range found {
		old := previous[k.scope+"\x00"+f.path]
		parts := chunks("skill", k.scope, f.path, f.body)
		same := len(parts) == len(old)
		for _, d := range parts {
			if old[d.Offset] != d.Text {
				same = false
				break
			}
		}
		if !same {
			a.Add("skill", k.scope, f.path, f.body)
		}
		next[k.scope+"\x00"+f.path] = k.scope
	}
	for k, sc := range a.Discovered {
		if l.AutoSkills && sc != "general" && sc != scope {
			next[k] = sc
			continue
		}
		if _, ok := next[k]; !ok {
			a.Add("skill", sc, strings.TrimPrefix(k, sc+"\x00"), "")
		}
	}
	a.Discovered = next
	return nil
}
func (l *Loop) resource(d Document, path, offset string) (string, error) {
	if !l.AutoSkills || d.Kind != "skill" || l.Agent.Discovered[d.Scope+"\x00"+d.Source] == "" {
		return "", errors.New("not an active skill")
	}
	root := filepath.Dir(d.Source)
	real, err := filepath.EvalSymlinks(root)
	if err != nil || real != root {
		return "", errors.New("skill root changed")
	}
	if qignore.Load(l.Session.Project).Ignored(filepath.Join(root, path), false) {
		return "", errors.New("excluded skill resource")
	}
	text, err := readResource(root, path)
	if err != nil {
		return "", err
	}
	start := 0
	if offset != "" {
		start, err = strconv.Atoi(offset)
	}
	runes := []rune(text)
	if err != nil || start < 0 || start > len(runes) {
		return "", errors.New("invalid character offset")
	}
	end := min(start+4096, len(runes))
	page := string(runes[start:end])
	if end < len(runes) {
		page += fmt.Sprintf("\n[More: use get_skill_resource with the same id, path %q and cursor %q]", path, strconv.Itoa(end))
	}
	return page, nil
}
