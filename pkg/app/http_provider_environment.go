package app

import (
	"errors"
	"net/http"

	"github.com/snowmerak/q/v2/internal/providerenv"
	"github.com/snowmerak/q/v2/pkg/app/config"
)

func providerEnvironmentNames(cfg config.Config) []string {
	names := make([]string, 0, len(cfg.LLM.Providers)+len(cfg.Decisions.Providers)+2)
	for _, provider := range cfg.LLM.Providers {
		names = append(names, provider.APIKeyEnv)
	}
	for _, provider := range cfg.Decisions.Providers {
		names = append(names, provider.APIKeyEnv)
	}
	names = append(names, cfg.Embeddings.APIKeyEnv, cfg.ASR.APIKeyEnv)
	return names
}

// handleReloadProviderEnvironment refreshes provider credentials referenced by
// api_key_env without restarting Q. Values stay in memory, errors and responses
// never include credential values, and a failed load or provider rebuild keeps
// the previously working credentials and clients active.
func (a *App) handleReloadProviderEnvironment(w http.ResponseWriter, r *http.Request) {
	cfg := a.currentConfig()
	settings := providerenv.Settings{
		Shell:   cfg.ProviderEnvironment.Shell,
		Command: cfg.ProviderEnvironment.Command,
	}
	values, result, err := providerenv.Load(r.Context(), settings, providerEnvironmentNames(cfg))
	if errors.Is(err, providerenv.ErrNotConfigured) {
		writeError(w, http.StatusConflict, "conflict", "set provider_environment.command in config.json to reload provider credentials", false, nil)
		return
	}
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid_input", err.Error(), false, nil)
		return
	}

	a.applyMu.Lock()
	defer a.applyMu.Unlock()

	current := a.currentConfig()
	previous := providerenv.Replace(values)
	if err := a.reloadProvidersWithOptions(r.Context(), current, true, true); err != nil {
		providerenv.Replace(previous)
		writeError(w, http.StatusBadGateway, "provider_reload_failed", err.Error(), true, nil)
		return
	}
	providerenv.Notify()
	writeJSON(w, http.StatusOK, result)
}
