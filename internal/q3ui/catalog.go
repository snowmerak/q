package q3ui

import (
	"context"
	"errors"
	"strings"

	"github.com/snowmerak/q/v3/pkg/app/config"
	"github.com/snowmerak/q/v3/pkg/llm/gateway"
)

// ID is the routable role value. Model is the upstream ID used by
// embeddings and Decisions aliases. Neither must be inferred from a label.
type modelChoice struct{ Provider, ID, Model string }
type modelCatalog struct {
	Models, Judges []modelChoice
	// Keyed by the full routed ID, including the provider prefix.
	ContextLengths map[string]int64
	Partial        bool
}

func (s *Server) catalog(ctx context.Context, refresh bool) (modelCatalog, error) {
	out := modelCatalog{Models: []modelChoice{}, Judges: []modelChoice{}, ContextLengths: make(map[string]int64)}
	s.mu.Lock()
	if s.ctx.Err() != nil {
		s.mu.Unlock()
		return out, context.Canceled
	}
	p, c := s.providers, s.cfg
	p.requests.Add(1)
	s.mu.Unlock()
	defer p.requests.Done()
	g, err := p.get(s.ctx, c)
	if err != nil {
		return out, err
	}
	get := g.Models
	if refresh {
		get = g.RefreshModels
	}
	list, err := get(ctx)
	if err != nil {
		return out, err
	}
	routes := map[string]string{}
	for _, provider := range c.LLM.Providers {
		if !provider.Enabled {
			continue
		}
		prefix := provider.Prefix
		if prefix == "" {
			prefix = provider.ID
		}
		routes[prefix] = provider.ID
	}
	for _, m := range list {
		if strings.HasPrefix(m.ID, "group:") {
			out.Models = append(out.Models, modelChoice{ID: m.ID, Model: m.ID})
			continue
		}
		prefix, raw, ok := strings.Cut(m.ID, "/")
		if ok && routes[prefix] != "" {
			out.Models = append(out.Models, modelChoice{Provider: routes[prefix], ID: m.ID, Model: raw})
			if m.DiscoveredContextLength > 0 {
				out.ContextLengths[m.ID] = m.DiscoveredContextLength
			}
		}
	}
	for _, m := range g.DecisionModels() {
		out.Judges = append(out.Judges, modelChoice{Provider: m.ProviderID, ID: m.ID, Model: m.Model})
	}
	out.Partial = g.ProviderInitError() != nil
	return out, nil
}

// A standalone embedding endpoint has no route in the shared LLM catalog.
// The settings form can also explicitly probe an endpoint before saving.
func standaloneModels(ctx context.Context, e config.EmbeddingsConfig) ([]string, error) {
	if e.ProviderID != "" || e.BaseURL == "" {
		return nil, errors.New("임베딩 API 주소를 먼저 입력하세요")
	}
	const prefix = "q3-embed"
	p := gateway.ProviderConfig{ID: prefix, Prefix: prefix, Enabled: true, Type: "openai-compatible", BaseURL: e.BaseURL, APIKeyEnv: e.APIKeyEnv}
	g, err := gateway.NewContext(ctx, gateway.Config{Providers: []gateway.ProviderConfig{p}})
	if err != nil {
		return nil, err
	}
	defer func() { _ = g.Close() }()
	models, err := g.Models(ctx)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, m := range models {
		out = append(out, strings.TrimPrefix(m.ID, prefix+"/"))
	}
	return out, nil
}
