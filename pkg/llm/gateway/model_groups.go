package gateway

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	llmprovider "github.com/snowmerak/q/v2/pkg/llm"
)

type ModelGroupConfig struct {
	Candidates []ModelCandidateConfig `json:"candidates"`
}
type ModelCandidateConfig struct {
	Model           string `json:"model"`
	ReasoningEffort string `json:"reasoning_effort,omitempty"`
	Timeout         string `json:"timeout,omitempty"`
}

type modelCandidate struct {
	ModelCandidateConfig
	timeout time.Duration
}

var groupName = regexp.MustCompile("^[a-zA-Z0-9_-][a-zA-Z0-9._-]{0,63}$")

func ValidateModelGroups(config Config) error {
	_, err := compileModelGroups(config)
	return err
}

func compileModelGroups(config Config) (map[string][]modelCandidate, error) {
	if len(config.ModelGroups) == 0 {
		return nil, nil
	}
	providers := map[string]ProviderConfig{}
	for _, p := range config.Providers {
		prefix := p.Prefix
		if prefix == "" {
			prefix = p.ID
		}
		providers[prefix] = p
	}
	groups := make(map[string][]modelCandidate, len(config.ModelGroups))
	for name, group := range config.ModelGroups {
		if !groupName.MatchString(name) || len(group.Candidates) == 0 {
			return nil, fmt.Errorf("invalid or empty model group %q", name)
		}
		id := "group:" + name
		seen := map[string]bool{}
		for _, c := range group.Candidates {
			prefix, backend, ok := strings.Cut(c.Model, "/")
			provider, known := providers[prefix]
			if !ok || !known || prefix == "" || strings.TrimSpace(backend) == "" || strings.TrimSpace(c.Model) != c.Model || seen[c.Model] {
				return nil, fmt.Errorf("%s: invalid, unknown or duplicate candidate %q", id, c.Model)
			}
			if len(provider.Models) > 0 && !slices.Contains(provider.Models, backend) {
				if effectiveProviderKind(provider) != "gemini" || !slices.ContainsFunc(provider.Models, func(s string) bool { return strings.TrimPrefix(s, "models/") == strings.TrimPrefix(backend, "models/") }) {
					return nil, fmt.Errorf("%s: model %q is not enabled", id, c.Model)
				}
			}
			seen[c.Model] = true
			var timeout time.Duration
			if c.Timeout != "" {
				d, err := time.ParseDuration(c.Timeout)
				if err != nil || d <= 0 {
					return nil, fmt.Errorf("%s: invalid timeout for %q", id, c.Model)
				}
				timeout = d
			}
			groups[id] = append(groups[id], modelCandidate{c, timeout})
		}
	}
	return groups, nil
}

func sortedGroupIDs(groups map[string][]modelCandidate) []string {
	return slices.Sorted(maps.Keys(groups))
}
func groupModel(id string) llmprovider.Model {
	return llmprovider.Model{ID: id, Object: "model", OwnedBy: "model_group"}
}

// A single probe is allowed when the cooldown ends. Direct requests never
// consult the circuit, so a group cannot disable an explicitly chosen model.
type modelCircuit struct {
	mu       sync.Mutex
	failures int
	until    time.Time
	probing  bool
}

func (c *modelCircuit) allow(now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.until.IsZero() {
		return true
	}
	if now.Before(c.until) || c.probing {
		return false
	}
	c.probing = true
	return true
}
func (c *modelCircuit) finish(success, retry bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.probing = false
	if success {
		c.until = time.Time{}
		c.failures = 0
		return
	}
	if retry {
		c.failures++
		if c.failures >= 3 {
			c.until = time.Now().Add(30 * time.Second)
		}
	}
}

type modelAttempt struct {
	ctx     context.Context
	cancel  context.CancelFunc
	route   *route
	backend string
	effort  string
	meta    llmprovider.ModelRoute
	grouped bool
}

func (a *modelAttempt) metadata(upstream string) *llmprovider.ModelRoute {
	if upstream != "" {
		a.meta.UpstreamModel = upstream
	}
	snapshot := a.meta
	return &snapshot
}

type requestError struct{ error }

func transientFailure(err error) bool {
	var invalid requestError
	if errors.As(err, &invalid) || errors.Is(err, context.Canceled) {
		return false
	}
	var api llmprovider.APIError
	if errors.As(err, &api) {
		return api.HTTPStatusCode() >= 500 && api.HTTPStatusCode() <= 599
	}
	var network net.Error
	return errors.Is(err, context.DeadlineExceeded) || errors.As(err, &network) && network.Timeout()
}

// start must not write to the caller. Streams commit to a candidate when
// the first event is available. The caller owns cancellation after success.
func (g *Gateway) dispatch(ctx context.Context, requested string, start func(*modelAttempt) error) (*modelAttempt, error) {
	candidates, grouped := g.groups[requested]
	if !grouped {
		candidates = []modelCandidate{{ModelCandidateConfig: ModelCandidateConfig{Model: requested}}}
	}
	var last error
	for index, c := range candidates {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		r, backend, err := g.resolve(c.Model)
		if err != nil {
			if !grouped {
				return nil, requestError{err}
			}
			// A configured provider may be disabled or unavailable at startup.
			continue
		}
		var circuit *modelCircuit
		if grouped {
			value, _ := g.circuits.LoadOrStore(c.Model, &modelCircuit{})
			circuit = value.(*modelCircuit)
			if !circuit.allow(time.Now()) {
				continue
			}
		}
		a := &modelAttempt{ctx: ctx, cancel: func() {}, route: r, backend: backend, effort: c.ReasoningEffort, grouped: grouped,
			meta: llmprovider.ModelRoute{RequestedModel: requested, ActualModel: c.Model, ProviderID: r.id, Fallback: index > 0}}
		if c.timeout > 0 {
			a.ctx, a.cancel = context.WithTimeout(ctx, c.timeout)
		}
		err = start(a)
		if err == nil {
			if circuit != nil {
				circuit.finish(true, false)
			}
			return a, nil
		}
		timedOut := a.ctx.Err() == context.DeadlineExceeded
		a.cancel()
		retry := ctx.Err() == nil && (timedOut || transientFailure(err))
		if circuit != nil {
			circuit.finish(false, retry)
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if !retry {
			return nil, err
		}
		last = err
	}
	if last == nil {
		last = fmt.Errorf("no available candidate for %q", requested)
	}
	return nil, last
}
