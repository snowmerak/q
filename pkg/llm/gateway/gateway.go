package gateway

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	llmprovider "github.com/snowmerak/q/v3/pkg/llm"
	"github.com/snowmerak/q/v3/pkg/llm/decisions"
	"github.com/snowmerak/q/v3/pkg/llm/providers/acp"
	"github.com/snowmerak/q/v3/pkg/llm/providers/anthropic"
	"github.com/snowmerak/q/v3/pkg/llm/providers/chatgpt"
	"github.com/snowmerak/q/v3/pkg/llm/providers/codex"
	"github.com/snowmerak/q/v3/pkg/llm/providers/gemini"
	"github.com/snowmerak/q/v3/pkg/llm/providers/openai"
)

var defaultRequestHeaders = []string{
	"X-OpenRouter-Cache",
	"X-OpenRouter-Cache-TTL",
	"X-OpenRouter-Cache-Clear",
	"X-Session-Id",
	"X-Grok-Conv-Id",
	"Anthropic-Beta",
}

var defaultResponseHeaders = []string{
	"X-OpenRouter-Cache-Status",
	"X-OpenRouter-Cache-Age",
	"X-OpenRouter-Cache-TTL",
	"X-Generation-Id",
	"Request-Id",
}

const (
	defaultModelCacheRefreshInterval = 15 * time.Minute
	defaultModelCacheRefreshTimeout  = 20 * time.Second
	minModelCacheRefreshInterval     = 5 * time.Minute
	maxModelCacheRefreshInterval     = 30 * time.Minute
)

type route struct {
	id                             string
	prefix                         string
	providerType                   string
	providerKind                   string
	provider                       llmprovider.Provider
	omitStreamUsage                bool
	models                         []string
	modelFilter                    *regexp.Regexp
	modelMetadata                  map[string]llmprovider.ModelMetadata
	modelCapabilityProfile         string
	cacheAffinityConfigured        bool
	responseCacheConfigured        bool
	responseCacheControlConfigured bool
	forwardHeaders                 map[string]struct{}
	forwardResponseHeaders         map[string]struct{}
	modelMu                        sync.RWMutex
	cachedModels                   []llmprovider.Model
	authProfile                    string
}

type Gateway struct {
	groups               map[string][]modelCandidate
	circuits             sync.Map // concrete model ID -> *modelCircuit
	decisions            *decisions.Registry
	routes               map[string]*route
	order                []*route
	providerInitErr      error
	modelBehaviors       map[string]ModelBehavior
	modelRefreshInterval time.Duration
	modelRefreshTimeout  time.Duration
	cacheCancel          context.CancelFunc
	cacheWG              sync.WaitGroup
	once                 sync.Once
}

func New(config Config) (*Gateway, error) {
	return NewContext(context.Background(), config)
}

// NewContext constructs a Gateway and warms its model cache. Cancelling ctx
// aborts startup discovery and closes any providers that were already built.
func NewContext(ctx context.Context, config Config) (*Gateway, error) {
	return newContext(ctx, config, false)
}

// NewPartialContext warms the model cache for providers that can be initialized.
// It reports skipped providers through ProviderInitError and fails if none are usable.
func NewPartialContext(ctx context.Context, config Config) (*Gateway, error) {
	return newContext(ctx, config, true)
}

// ProviderInitError describes providers skipped when constructing this Gateway.
func (g *Gateway) ProviderInitError() error {
	return g.providerInitErr
}

func newContext(ctx context.Context, config Config, allowPartial bool) (*Gateway, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ValidateModelBehaviors(config.ModelBehaviors); err != nil {
		return nil, fmt.Errorf("gateway: %w", err)
	}
	groups, err := compileModelGroups(config)
	if err != nil {
		return nil, err
	}
	refreshInterval, refreshTimeout, err := modelCacheSettings(config)
	if err != nil {
		return nil, err
	}
	gateway := &Gateway{
		groups:               groups,
		routes:               make(map[string]*route),
		modelBehaviors:       cloneModelBehaviors(config.ModelBehaviors),
		modelRefreshInterval: refreshInterval,
		modelRefreshTimeout:  refreshTimeout,
	}
	prefixes := make(map[string]struct{}, len(config.Providers))
	var providerErrors []error
	if len(config.Decisions.Providers) > 0 || len(config.Decisions.Models) > 0 || config.Decisions.DefaultModelID != "" {
		build := decisions.NewRegistry
		if allowPartial {
			build = decisions.NewPartialRegistry
		}
		reg, err := build(config.Decisions, os.Getenv)
		if err != nil {
			if !allowPartial {
				return nil, err
			}
			providerErrors = append(providerErrors, err)
		} else {
			gateway.decisions = reg
			if err := reg.ProviderInitError(); err != nil {
				providerErrors = append(providerErrors, err)
			}
		}
	}
	for _, providerConfig := range config.Providers {
		if !providerConfig.Enabled {
			continue
		}
		prefix := providerConfig.Prefix
		if prefix == "" {
			prefix = providerConfig.ID
		}
		if _, exists := prefixes[prefix]; exists {
			_ = gateway.Close()
			return nil, fmt.Errorf("gateway: duplicate provider prefix %q", prefix)
		}
		prefixes[prefix] = struct{}{}
		var provider llmprovider.Provider
		err := providerConfig.validate()
		if err != nil {
			err = fmt.Errorf("gateway: %w", err)
		} else {
			provider, err = buildProvider(providerConfig)
		}
		if err != nil {
			if !allowPartial {
				_ = gateway.Close()
				return nil, err
			}
			providerErrors = append(providerErrors, err)
			continue
		}
		providerKind := effectiveProviderKind(providerConfig)
		modelCapabilityProfile := providerModelCapabilityProfile(providerConfig)
		var modelFilter *regexp.Regexp
		if pattern := strings.TrimSpace(providerConfig.ModelFilterRegex); pattern != "" {
			modelFilter, _ = regexp.Compile(pattern)
		}
		route := &route{
			id: providerConfig.ID, prefix: prefix, providerType: providerConfig.Type, providerKind: providerKind, provider: provider,
			models:                         append([]string(nil), providerConfig.Models...),
			modelFilter:                    modelFilter,
			modelMetadata:                  cloneModelMetadata(providerConfig.ModelMetadata),
			modelCapabilityProfile:         modelCapabilityProfile,
			cacheAffinityConfigured:        providerCacheAffinityConfigured(providerConfig, providerKind),
			responseCacheConfigured:        providerResponseCacheConfigured(providerConfig, providerKind),
			responseCacheControlConfigured: providerHasResponseCacheControl(providerConfig),
			forwardHeaders:                 headerSet(append(defaultRequestHeaders, providerConfig.ForwardHeaders...)),
			forwardResponseHeaders:         headerSet(append(defaultResponseHeaders, providerConfig.ForwardResponseHeaders...)),
		}
		if opts, ok := providerConfig.Body["stream_options"].(map[string]any); ok {
			route.omitStreamUsage = opts["include_usage"] == false
		}
		for index, model := range route.models {
			route.models[index] = route.normalizeStaticModelID(model)
		}
		gateway.routes[prefix] = route
		gateway.order = append(gateway.order, route)
	}
	gateway.providerInitErr = errors.Join(providerErrors...)
	if len(gateway.routes) == 0 && gateway.decisions == nil {
		if gateway.providerInitErr != nil {
			return nil, gateway.providerInitErr
		}
		return nil, errors.New("gateway: no providers are enabled")
	}
	sort.Slice(gateway.order, func(i, j int) bool { return gateway.order[i].prefix < gateway.order[j].prefix })

	// Warm the cache before the Gateway is returned so the first /v1/models
	// request never waits on backend discovery. Individual provider failures
	// produce an empty cache entry and do not prevent startup.
	warmupContext, cancelWarmup := context.WithTimeout(ctx, gateway.modelRefreshTimeout)
	gateway.refreshModelCache(warmupContext)
	cancelWarmup()
	if err := ctx.Err(); err != nil {
		_ = gateway.Close()
		return nil, fmt.Errorf("gateway: initialize: %w", err)
	}

	cacheContext, cancelCache := context.WithCancel(context.Background())
	gateway.cacheCancel = cancelCache
	gateway.cacheWG.Add(1)
	go gateway.refreshModelCacheLoop(cacheContext)
	return gateway, nil
}

func modelCacheSettings(config Config) (time.Duration, time.Duration, error) {
	refreshInterval := defaultModelCacheRefreshInterval
	if config.ModelCacheRefreshInterval != "" {
		parsed, err := time.ParseDuration(config.ModelCacheRefreshInterval)
		if err != nil {
			return 0, 0, fmt.Errorf("gateway: parse model_cache_refresh_interval: %w", err)
		}
		refreshInterval = parsed
	}
	if refreshInterval < minModelCacheRefreshInterval || refreshInterval > maxModelCacheRefreshInterval {
		return 0, 0, fmt.Errorf("gateway: model_cache_refresh_interval must be between %s and %s", minModelCacheRefreshInterval, maxModelCacheRefreshInterval)
	}

	refreshTimeout := defaultModelCacheRefreshTimeout
	if config.ModelCacheRefreshTimeout != "" {
		parsed, err := time.ParseDuration(config.ModelCacheRefreshTimeout)
		if err != nil {
			return 0, 0, fmt.Errorf("gateway: parse model_cache_refresh_timeout: %w", err)
		}
		refreshTimeout = parsed
	}
	if refreshTimeout <= 0 {
		return 0, 0, errors.New("gateway: model_cache_refresh_timeout must be positive")
	}
	return refreshInterval, refreshTimeout, nil
}

func buildProvider(config ProviderConfig) (llmprovider.Provider, error) {
	switch config.Type {
	case "acp":
		settings := config.ACP
		initTimeout, _ := time.ParseDuration(settings.InitTimeout)
		environment := make([]string, 0, len(settings.Environment))
		for key, value := range settings.Environment {
			environment = append(environment, key+"="+value)
		}
		sort.Strings(environment)
		return acp.New(
			acp.WithCommand(settings.Command, settings.Args...),
			acp.WithEnvironment(environment...),
			acp.WithWorkingDirectory(settings.WorkingDirectory),
			acp.WithModel(settings.Model),
			acp.WithMode(settings.Mode),
			acp.WithPermissionPolicy(settings.PermissionPolicy),
			acp.WithInitTimeout(initTimeout),
		), nil
	case "chatgpt":
		return chatgpt.New(chatgpt.Options{Directory: config.ChatGPT.Directory, AppID: config.ChatGPT.AppID, AppName: config.ChatGPT.AppName})
	case "anthropic", "claude", "gemini":
		apiKey := config.APIKey
		if config.APIKeyEnv != "" {
			apiKey = os.Getenv(config.APIKeyEnv)
			if apiKey == "" {
				return nil, fmt.Errorf("gateway: provider %q environment variable %s is empty", config.ID, config.APIKeyEnv)
			}
		}
		if apiKey == "" {
			return nil, fmt.Errorf("gateway: provider %q requires api_key or api_key_env", config.ID)
		}
		if config.Type == "gemini" {
			options := []gemini.Option{gemini.WithAPIKey(apiKey)}
			if config.BaseURL != "" {
				options = append(options, gemini.WithBaseURL(config.BaseURL))
			}
			for key, value := range config.Headers {
				options = append(options, gemini.WithHeader(key, value))
			}
			for key, value := range config.Body {
				options = append(options, gemini.WithBodyField(key, value))
			}
			return gemini.New(options...), nil
		}
		options := []anthropic.Option{anthropic.WithAPIKey(apiKey)}
		if config.BaseURL != "" {
			options = append(options, anthropic.WithBaseURL(config.BaseURL))
		}
		for key, value := range config.Headers {
			options = append(options, anthropic.WithHeader(key, value))
		}
		for key, value := range config.Body {
			options = append(options, anthropic.WithBodyField(key, value))
		}
		return anthropic.New(options...), nil
	case "codex", "codex-app-server":
		options := make([]codex.Option, 0, 10)
		codexConfig := config.Codex
		if codexConfig.Command != "" || len(codexConfig.Args) > 0 {
			command := codexConfig.Command
			if command == "" {
				command = "codex"
			}
			args := codexConfig.Args
			if len(args) == 0 {
				args = []string{"app-server", "--listen", "stdio://"}
			}
			options = append(options, codex.WithCommand(command, args...))
		}
		if len(codexConfig.Environment) > 0 {
			environment := make([]string, 0, len(codexConfig.Environment))
			for key, value := range codexConfig.Environment {
				environment = append(environment, key+"="+value)
			}
			sort.Strings(environment)
			options = append(options, codex.WithEnvironment(environment...))
		}
		if codexConfig.Model != "" {
			options = append(options, codex.WithModel(codexConfig.Model))
		}
		if codexConfig.WorkingDirectory != "" {
			options = append(options, codex.WithWorkingDirectory(codexConfig.WorkingDirectory))
		}
		if codexConfig.Minimal != nil {
			options = append(options, codex.WithMinimalEnabled(*codexConfig.Minimal))
		}
		if codexConfig.BaseInstructions != "" {
			options = append(options, codex.WithBaseInstructions(codexConfig.BaseInstructions))
		}
		if len(codexConfig.ThreadStart) > 0 {
			options = append(options, codex.WithThreadStartParams(codexConfig.ThreadStart))
		}
		if codexConfig.Sandbox != "" {
			options = append(options, codex.WithSandbox(codex.SandboxMode(codexConfig.Sandbox)))
		}
		if codexConfig.ApprovalPolicy != "" {
			options = append(options, codex.WithApprovalPolicy(codex.ApprovalPolicy(codexConfig.ApprovalPolicy)))
		}
		if codexConfig.Ephemeral != nil {
			options = append(options, codex.WithEphemeral(*codexConfig.Ephemeral))
		}
		if codexConfig.ServiceName != "" {
			options = append(options, codex.WithServiceName(codexConfig.ServiceName))
		}
		if codexConfig.ExperimentalAPI != nil {
			options = append(options, codex.WithExperimentalAPI(*codexConfig.ExperimentalAPI))
		}
		cacheConfig := codexConfig.ConversationCache
		if cacheConfig.Type != "" || cacheConfig.TTL != "" || cacheConfig.MaxEntries > 0 {
			var ttl time.Duration
			if cacheConfig.TTL != "" {
				ttl, _ = time.ParseDuration(cacheConfig.TTL)
			}
			var conversationCache codex.ConversationCache
			if cacheConfig.Type == "redis" {
				redisConfig := cacheConfig.Redis
				if redisConfig.KeyPrefix == "" {
					redisConfig.KeyPrefix = "llm-provider:codex:" + config.ID + ":conversation:"
				}
				redisCache, cacheErr := codex.NewRedisConversationCache(codex.RedisConversationCacheOptions{
					Addresses: redisConfig.Addresses, Username: redisConfig.Username,
					Password: redisConfig.Password, Database: redisConfig.Database,
					ClientName: redisConfig.ClientName, KeyPrefix: redisConfig.KeyPrefix,
				})
				if cacheErr != nil {
					return nil, fmt.Errorf("gateway: provider %q create Redis conversation cache: %w", config.ID, cacheErr)
				}
				conversationCache = redisCache
			} else {
				conversationCache = codex.NewMemoryConversationCache(cacheConfig.MaxEntries)
			}
			options = append(options, codex.WithConversationCache(conversationCache, ttl))
		}
		return codex.New(options...), nil
	case "grok", "xai", "openrouter", "openai-compatible":
		baseURL := config.BaseURL
		if config.Type == "openrouter" && baseURL == "" {
			baseURL = defaultOpenRouterBaseURL
		}
		if (config.Type == "grok" || config.Type == "xai") && baseURL == "" {
			baseURL = defaultXAIBaseURL
		}
		apiKey := config.APIKey
		if config.APIKeyEnv != "" {
			apiKey = os.Getenv(config.APIKeyEnv)
			if apiKey == "" {
				return nil, fmt.Errorf("gateway: provider %q environment variable %s is empty", config.ID, config.APIKeyEnv)
			}
		}
		if (config.Type == "openrouter" || config.Type == "grok" || config.Type == "xai") && apiKey == "" {
			return nil, fmt.Errorf("gateway: provider %q requires api_key or api_key_env", config.ID)
		}
		options := []openai.Option{openai.WithBaseURL(baseURL), openai.WithAPIKey(apiKey), openai.WithStreamUsage()}
		if config.Type == "openrouter" {
			options = append(options, openai.WithReasoningEffortObject())
		}
		for key, value := range config.Headers {
			options = append(options, openai.WithHeader(key, value))
		}
		for key, value := range config.Body {
			options = append(options, openai.WithBodyField(key, value))
		}
		return openai.New(options...), nil
	default:
		return nil, fmt.Errorf("gateway: provider %q has unsupported type %q", config.ID, config.Type)
	}
}

func (g *Gateway) Models(ctx context.Context) ([]llmprovider.Model, error) {
	models := make([]llmprovider.Model, 0)
	for _, route := range g.order {
		if provider, ok := route.provider.(*chatgpt.Provider); ok {
			if status, err := provider.Status(ctx); err == nil {
				g.syncChatGPTModels(ctx, route, status)
			}
		}
		models = append(models, route.modelsFromCache()...)
	}
	for _, id := range sortedGroupIDs(g.groups) {
		models = append(models, groupModel(id))
	}
	return models, nil
}

// DecisionModels returns the same filtered catalog as /v1/decisions/models.
func (g *Gateway) DecisionModels() []decisions.ModelInfo {
	return g.decisions.ListModels()
}

// RefreshModels forces an immediate model discovery pass and returns the
// updated model list.
func (g *Gateway) RefreshModels(ctx context.Context) ([]llmprovider.Model, error) {
	if g == nil {
		return nil, nil
	}
	refreshCtx, cancel := context.WithTimeout(ctx, g.modelRefreshTimeout)
	defer cancel()
	g.refreshModelCache(refreshCtx)
	return g.Models(ctx)
}

// WaitForAuthentication drains sign-in transactions after HTTP requests have
// stopped reaching this Gateway, before closing a retired generation.
func (g *Gateway) WaitForAuthentication(ctx context.Context) error {
	for _, entry := range g.order {
		if waiter, ok := entry.provider.(interface{ WaitForLogin(context.Context) error }); ok {
			if err := waiter.WaitForLogin(ctx); err != nil {
				return err
			}
		}
	}
	return nil
}

// Model returns the OpenAI-compatible model object for a prefixed model ID.
func (g *Gateway) Model(ctx context.Context, id string) (llmprovider.Model, error) {
	if _, ok := g.groups[id]; ok {
		return groupModel(id), nil
	}
	prefix, backendModel, found := strings.Cut(id, "/")
	if !found || prefix == "" {
		return llmprovider.Model{}, fmt.Errorf("gateway: model %q must use a configured provider prefix", id)
	}
	route := g.routes[prefix]
	if route == nil {
		return llmprovider.Model{}, fmt.Errorf("gateway: model %q uses unknown provider prefix %q", id, prefix)
	}
	canonicalID := prefix + "/" + route.normalizeStaticModelID(backendModel)
	models := route.modelsFromCache()
	for _, model := range models {
		if model.ID == canonicalID {
			return model, nil
		}
	}
	return llmprovider.Model{}, fmt.Errorf("gateway: model %q was not found", id)
}

func (g *Gateway) discoverRouteModels(ctx context.Context, route *route) ([]llmprovider.Model, error) {
	lister, canList := route.provider.(llmprovider.ModelLister)
	if len(route.models) == 0 {
		if !canList {
			return nil, fmt.Errorf("gateway: provider %q cannot list models and has no static models", route.id)
		}
		listed, err := lister.ListModels(ctx)
		if err != nil {
			return nil, fmt.Errorf("gateway: list models for %q: %w", route.id, err)
		}
		listed = filterRouteModels(route, listed)
		applyKnownModelCapabilities(route, listed)
		applyModelOverrides(route, listed)
		return prefixedModels(route, listed), nil
	}

	// Static models remain the authoritative allowlist. If discovery works, use
	// it only to enrich the allowlisted entries with upstream metadata.
	metadata := make(map[string]llmprovider.Model)
	if canList {
		if listed, err := lister.ListModels(ctx); err == nil {
			for _, model := range listed {
				metadata[route.normalizeStaticModelID(model.ID)] = model
			}
		}
	}
	listed := make([]llmprovider.Model, 0, len(route.models))
	for _, id := range route.models {
		model := llmprovider.Model{ID: id, Object: "model", OwnedBy: route.id}
		if upstream, ok := metadata[id]; ok {
			model.Created = upstream.Created
			model.ContextLength = upstream.ContextLength
			model.MaxOutputTokens = upstream.MaxOutputTokens
			model.Capabilities = cloneModelCapabilities(upstream.Capabilities)
		}
		if route.providerType == "acp" && model.Capabilities == nil {
			toolCalling := false
			model.Capabilities = &llmprovider.ModelCapabilities{ToolCalling: &toolCalling}
		}
		listed = append(listed, model)
	}
	listed = filterRouteModels(route, listed)
	applyKnownModelCapabilities(route, listed)
	applyModelOverrides(route, listed)
	return prefixedModels(route, listed), nil
}

func filterRouteModels(route *route, listed []llmprovider.Model) []llmprovider.Model {
	if route.modelFilter == nil || len(listed) == 0 {
		return listed
	}
	filtered := make([]llmprovider.Model, 0, len(listed))
	for _, model := range listed {
		if route.modelFilter.MatchString(model.ID) {
			filtered = append(filtered, model)
		}
	}
	return filtered
}

func providerModelCapabilityProfile(config ProviderConfig) string {
	if effectiveProviderKind(config) == "grok" {
		return "xai"
	}
	return ""
}

func effectiveProviderKind(config ProviderConfig) string {
	if config.Kind != "" {
		kind, _ := canonicalProviderKind(config.Kind)
		return kind
	}
	switch config.Type {
	case "openrouter":
		return "openrouter"
	case "grok", "xai":
		return "grok"
	case "anthropic", "claude":
		return "anthropic"
	case "gemini":
		return "gemini"
	case "codex", "codex-app-server":
		return "codex"
	case "chatgpt":
		return "chatgpt"
	case "acp":
		return "acp"
	case "openai-compatible":
		if config.BaseURL != "" {
			endpoint, err := url.Parse(config.BaseURL)
			if err == nil {
				host := endpoint.Hostname()
				if strings.EqualFold(host, "api.x.ai") {
					return "grok"
				}
				if strings.EqualFold(host, "generativelanguage.googleapis.com") {
					return "generic"
				}
			}
		}
		return "openai"
	default:
		return ""
	}
}

func applyKnownModelCapabilities(route *route, models []llmprovider.Model) {
	if route.modelCapabilityProfile != "xai" {
		return
	}
	for index := range models {
		reasoning, known := knownXAIReasoningCapabilities(models[index].ID)
		if !known {
			continue
		}
		if models[index].Capabilities == nil {
			models[index].Capabilities = &llmprovider.ModelCapabilities{}
		}
		if models[index].Capabilities.Reasoning == nil {
			models[index].Capabilities.Reasoning = reasoning
		}
	}
}

func knownXAIReasoningCapabilities(model string) (*llmprovider.ReasoningCapabilities, bool) {
	switch model {
	case "grok-4.5", "grok-4.5-latest", "grok-build-latest":
		return &llmprovider.ReasoningCapabilities{
			Supported: true, Control: llmprovider.ReasoningControlEffort,
			SupportedEfforts: []string{"low", "medium", "high"}, DefaultEffort: "high",
			Mandatory: true,
		}, true
	case "grok-4.20-multi-agent":
		return &llmprovider.ReasoningCapabilities{
			Supported: true, Control: llmprovider.ReasoningControlEffort,
			SupportedEfforts: []string{"low", "medium", "high", "xhigh"},
		}, true
	default:
		return nil, false
	}
}

func (g *Gateway) refreshModelCache(ctx context.Context) {
	var wait sync.WaitGroup
	if g.decisions != nil {
		wait.Go(func() { _ = g.decisions.RefreshModels(ctx) })
	}
	for _, routeEntry := range g.order {
		wait.Add(1)
		go func(routeEntry *route) {
			defer wait.Done()
			models, err := g.discoverRouteModels(ctx, routeEntry)
			if err != nil {
				models = nil
			}
			routeEntry.storeModels(models)
		}(routeEntry)
	}
	wait.Wait()
}

func (g *Gateway) refreshModelCacheLoop(ctx context.Context) {
	defer g.cacheWG.Done()
	ticker := time.NewTicker(g.modelRefreshInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			refreshContext, cancel := context.WithTimeout(ctx, g.modelRefreshTimeout)
			g.refreshModelCache(refreshContext)
			cancel()
		}
	}
}

func (r *route) storeModels(models []llmprovider.Model) {
	r.modelMu.Lock()
	defer r.modelMu.Unlock()
	r.cachedModels = cloneModels(models)
}

func (r *route) modelsFromCache() []llmprovider.Model {
	r.modelMu.RLock()
	defer r.modelMu.RUnlock()
	return cloneModels(r.cachedModels)
}

func cloneModels(source []llmprovider.Model) []llmprovider.Model {
	result := append([]llmprovider.Model(nil), source...)
	for index := range result {
		result[index].Capabilities = cloneModelCapabilities(result[index].Capabilities)
	}
	return result
}

// ContextLengths resolves Q3's budgets at the start of an operation. LM Studio
// can reload an instance between catalog refreshes. Query it once per route,
// skipping manually configured models even when they are missing from discovery.
func (g *Gateway) ContextLengths(ctx context.Context, ids ...string) map[string]int {
	out := make(map[string]int, len(ids))
	live := make(map[*route]map[string]int64)
	for _, id := range ids {
		r, raw, err := g.resolve(id)
		if err != nil {
			continue
		}
		if n := r.modelMetadata[raw].ContextLength; n > 0 {
			out[id] = int(n)
			continue
		}
		model, err := g.Model(ctx, id)
		if err != nil {
			continue
		}
		out[id] = int(model.ContextLength)
		if provider, ok := r.provider.(*openai.Provider); ok && r.providerType == "openai-compatible" {
			if _, checked := live[r]; !checked {
				live[r] = provider.LoadedContexts(ctx, r.modelsFromCache())
			}
			if n, found := live[r][raw]; found {
				out[id] = int(max(0, n))
			}
		}
	}
	return out
}

func applyModelOverrides(route *route, models []llmprovider.Model) {
	for index := range models {
		models[index].DiscoveredContextLength = models[index].ContextLength
		override, ok := route.modelMetadata[models[index].ID]
		if !ok && route.providerKind == "gemini" && len(route.models) > 0 {
			override, ok = route.modelMetadata["models/"+models[index].ID]
		}
		if !ok {
			continue
		}
		if override.ContextLength > 0 {
			models[index].ContextLength = override.ContextLength
		}
		if override.MaxOutputTokens > 0 {
			models[index].MaxOutputTokens = override.MaxOutputTokens
		}
		if override.Capabilities != nil {
			capabilities := cloneModelCapabilities(override.Capabilities)
			if discovered := models[index].Capabilities; discovered != nil {
				if capabilities.ToolCalling == nil {
					capabilities.ToolCalling = discovered.ToolCalling
				}
				if capabilities.Reasoning == nil {
					capabilities.Reasoning = discovered.Reasoning
				}
				if capabilities.ACP == nil {
					capabilities.ACP = discovered.ACP
				}
			}
			models[index].Capabilities = capabilities
		}
	}
}

func cloneModelMetadata(source map[string]llmprovider.ModelMetadata) map[string]llmprovider.ModelMetadata {
	if len(source) == 0 {
		return nil
	}
	result := make(map[string]llmprovider.ModelMetadata, len(source))
	for model, metadata := range source {
		metadata.Capabilities = cloneModelCapabilities(metadata.Capabilities)
		result[model] = metadata
	}
	return result
}

func cloneModelCapabilities(source *llmprovider.ModelCapabilities) *llmprovider.ModelCapabilities {
	if source == nil {
		return nil
	}
	result := &llmprovider.ModelCapabilities{Decisions: source.Decisions}
	if source.ToolCalling != nil {
		value := *source.ToolCalling
		result.ToolCalling = &value
	}
	if source.Reasoning != nil {
		reasoning := *source.Reasoning
		reasoning.SupportedEfforts = append([]string(nil), source.Reasoning.SupportedEfforts...)
		if source.Reasoning.DefaultEnabled != nil {
			value := *source.Reasoning.DefaultEnabled
			reasoning.DefaultEnabled = &value
		}
		result.Reasoning = &reasoning
	}
	if source.ACP != nil {
		acp := *source.ACP
		acp.AvailableModes = append([]string(nil), source.ACP.AvailableModes...)
		result.ACP = &acp
	}
	return result
}

func prefixedModels(route *route, listed []llmprovider.Model) []llmprovider.Model {
	models := make([]llmprovider.Model, 0, len(listed))
	for _, model := range listed {
		model.ID = route.prefix + "/" + model.ID
		if model.Object == "" {
			model.Object = "model"
		}
		if model.OwnedBy == "" {
			model.OwnedBy = route.id
		}
		models = append(models, model)
	}
	return models
}

func (g *Gateway) resolve(model string) (*route, string, error) {
	prefix, backendModel, found := strings.Cut(model, "/")
	if !found || prefix == "" || backendModel == "" {
		return nil, "", fmt.Errorf("model %q must use a configured provider prefix", model)
	}
	route := g.routes[prefix]
	if route == nil {
		return nil, "", fmt.Errorf("model %q uses unknown provider prefix %q", model, prefix)
	}
	normalizedModel := route.normalizeStaticModelID(backendModel)
	if len(route.models) > 0 && !contains(route.models, normalizedModel) {
		return nil, "", fmt.Errorf("model %q is not enabled for provider %q", backendModel, route.id)
	}
	return route, normalizedModel, nil
}

func (r *route) normalizeStaticModelID(id string) string {
	if r.providerKind == "gemini" && len(r.models) > 0 {
		return strings.TrimPrefix(id, "models/")
	}
	return id
}

func (g *Gateway) Close() error {
	var result error
	g.once.Do(func() {
		if g.cacheCancel != nil {
			g.cacheCancel()
			g.cacheWG.Wait()
		}
		for _, route := range g.order {
			result = errors.Join(result, route.provider.Close())
		}
	})
	return result
}

func headerSet(values []string) map[string]struct{} {
	result := make(map[string]struct{}, len(values))
	for _, value := range values {
		if value != "" {
			result[http.CanonicalHeaderKey(value)] = struct{}{}
		}
	}
	return result
}

func contains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
