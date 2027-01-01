package openai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	llm "github.com/snowmerak/q/v3/pkg/llm"
)

// LoadedContexts checks LM Studio's native catalog for the contexts allocated
// to loaded instances. Other servers keep their OpenAI catalog metadata.
func (p *Provider) LoadedContexts(ctx context.Context, models []llm.Model) map[string]int64 {
	base := strings.TrimRight(p.config.baseURL, "/")
	u, err := url.Parse(base)
	if err != nil || !strings.HasSuffix(u.Path, "/v1") || u.RawQuery != "" || u.Fragment != "" || len(models) == 0 {
		return nil
	}
	studio := u.Port() == "1234"
	for _, m := range models {
		switch strings.ToLower(m.OwnedBy) {
		case "organization_owner", "lmstudio", "lm-studio", "lm studio":
			studio = true
		}
	}
	if !studio {
		return nil
	}
	// Keep the original origin, proxy prefix and authentication. Never
	// follow redirects for this optional metadata request.
	native := *p
	client := *p.config.httpClient
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	native.config.httpClient = &client
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	for _, version := range []string{"v1", "v0"} {
		native.config.baseURL = strings.TrimSuffix(base, "/v1") + "/api/" + version
		if loaded := native.loadedContexts(ctx); loaded != nil {
			return loaded
		}
	}
	return nil
}

func (p *Provider) loadedContexts(ctx context.Context) map[string]int64 {
	resp, err := p.doRequest(ctx, http.MethodGet, "/models", nil, nil, false)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	var catalog struct {
		Models []struct {
			Key       string `json:"key"`
			Instances []struct {
				ID     string `json:"id"`
				Config struct {
					Length int64 `json:"context_length"`
				} `json:"config"`
			} `json:"loaded_instances"`
		} `json:"models"`
		Data []struct {
			ID     string `json:"id"`
			Length int64  `json:"loaded_context_length"`
		} `json:"data"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&catalog) != nil || (catalog.Models == nil && catalog.Data == nil) {
		return nil
	}
	loaded := make(map[string]int64)
	for _, m := range catalog.Data {
		loaded[m.ID] = m.Length
	}
	for _, m := range catalog.Models {
		// An unloaded or ambiguous key has no reliable context. In particular,
		// max_context_length is an architecture limit, not an allocation.
		if m.Key != "" {
			loaded[m.Key] = 0
			if len(m.Instances) == 1 {
				loaded[m.Key] = m.Instances[0].Config.Length
			}
		}
	}
	for _, m := range catalog.Models {
		for _, instance := range m.Instances {
			if instance.ID != "" {
				loaded[instance.ID] = instance.Config.Length
			}
		}
	}
	return loaded
}
