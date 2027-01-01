package q3

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/snowmerak/q/v3/pkg/app/config"
)

// ConfigureModels resolves each role for this operation without changing shared gateways.
func (l *Loop) ConfigureModels(cfg config.Config, chatOverride string) {
	roles, models := cfg.LLM.Roles, l.Agent.Models
	l.guard = newToolGuard(cfg, models.Decisions)
	l.Model = cmp.Or(chatOverride, models.Chat, roles.ChatModel)
	l.AutoSkills = cfg.Q3 != nil && cfg.Q3.AutoSkills
	l.ACP = false
	for _, p := range cfg.LLM.Providers {
		if p.Type == "acp" && p.Enabled && strings.HasPrefix(l.Model, cmp.Or(p.Prefix, p.ID)+"/") {
			l.ACP = true
		}
	}
	l.Effort = roles.ChatReasoningEffort
	l.ReviewModel = cmp.Or(models.Review, roles.MemoryModel)
	l.ReviewEffort = roles.MemoryReasoningEffort
	if l.ReviewModel == "" {
		l.ReviewModel, l.ReviewEffort = l.Model, l.Effort
	}
}

func LoadConfig(dir string) (config.Config, error) {
	path := filepath.Join(dir, config.FileName)
	c, err := config.Load(path)
	if err != nil {
		return c, err
	}
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		c.Embeddings = config.EmbeddingsConfig{Enabled: true, BaseURL: "http://macstudio:1234/v1", Model: "text-embedding-embeddinggemma-2", Revision: "embeddinggemma-2-v1", Dimensions: 768, QueryPrefix: "task: search result | query: ", DocumentPrefix: "title: none | text: ", TimeoutMS: 30000}
	}
	if c.Q3 == nil {
		c.Q3 = &config.Q3Config{IdleSeconds: 30, AutoSkills: true}
	}
	return c, ValidateConfig(c)
}

func ValidateConfig(c config.Config) error {
	if err := c.Validate(); err != nil {
		return err
	}
	g := c.Server.Gateway
	if g.Enabled && g.NoAuth && !net.ParseIP(g.ListenIP).IsLoopback() {
		return errors.New("외부 주소에서 게이트웨이를 열려면 API 키가 필요합니다")
	}
	if c.Embeddings.Enabled && c.Embeddings.TimeoutMS <= 0 {
		return errors.New("임베딩 제한 시간을 확인하세요")
	}
	ids, prefixes := map[string]bool{}, map[string]bool{}
	for _, p := range c.LLM.Providers {
		prefix := p.Prefix
		if prefix == "" {
			prefix = p.ID
		}
		if strings.TrimSpace(p.ID) == "" || ids[p.ID] || p.Enabled && prefixes[prefix] {
			return fmt.Errorf("공급자 ID 또는 접두사를 확인하세요 (%s)", p.ID)
		}
		ids[p.ID] = true
		if p.Enabled {
			prefixes[prefix] = true
		}
		if err := p.Validate(); err != nil {
			return err
		}
		if c.Embeddings.Enabled && c.Embeddings.ProviderID == p.ID && !p.Enabled {
			return errors.New("임베딩 공급자가 꺼져 있습니다")
		}
	}
	if c.Q3 == nil {
		return errors.New("Q3 설정을 확인하세요")
	}
	q := c.Q3
	switch q.ToolApproval {
	case "", "request", "auto", "always":
	default:
		return errors.New("도구 승인 방식을 확인하세요")
	}
	switch q.Theme {
	case "", "system", "light", "dark":
	default:
		return errors.New("화면 테마는 시스템, 라이트, 다크 중 하나를 선택하세요")
	}
	if q.IdleSeconds < 0 || q.IdleSeconds > 86400 {
		return errors.New("회고 대기 시간은 0~86400초입니다")
	}
	if q.Driver != "" {
		if q.Driver != "qdrant" && q.Driver != "opensearch" {
			return errors.New("검색 서버 종류를 확인하세요")
		}
		u, err := url.Parse(q.URL)
		if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return errors.New("검색 서버 주소를 확인하세요")
		}
		if q.Index != "" && !regexp.MustCompile("^[a-z][a-z0-9_-]{0,62}$").MatchString(q.Index) {
			return errors.New("색인 이름은 영문 소문자로 시작하는 1~63자입니다")
		}
	}
	return nil
}

// Explicit environment overrides remain available for temporary CLI runs.
func SearchSettings(c config.Config) config.Q3Config {
	var q config.Q3Config
	if c.Q3 != nil {
		q = *c.Q3
	}
	for k, dst := range map[string]*string{"Q3_SEARCH_DRIVER": &q.Driver, "Q3_SEARCH_URL": &q.URL, "Q3_SEARCH_INDEX": &q.Index, "Q3_GARU_DIR": &q.GaruDir} {
		if v, ok := os.LookupEnv(k); ok {
			*dst = v
		}
	}
	if q.Driver == "" {
		q.URL = ""
	}
	return q
}

// ProbeSearch uses a synthetic query and no user records. Opening the index
// creates the target schema if needed, as it does in a normal Q3 session.
func ProbeSearch(ctx context.Context, dir string, c config.Config) (string, error) {
	lib, err := NewLibrary(ctx, dir, c, io.Discard)
	if err != nil {
		return "", err
	}
	if lib == nil {
		return "", errors.New("검색 서버를 선택하세요")
	}
	defer lib.Close()
	_, err = lib.search.Find(ctx, "q3-connection-test", "general", "archive", "한국어 연결 확인", 1)
	return lib.search.name, err
}
