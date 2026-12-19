package app

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/snowmerak/q/v2/pkg/app/config"
	"github.com/snowmerak/q/v2/pkg/knowledge"
	"github.com/snowmerak/q/v2/pkg/runtime"
	"github.com/snowmerak/q/v2/pkg/storage"
	"github.com/snowmerak/q/v2/web"
)

type apiErrorBody struct {
	Error apiErrorDetail `json:"error"`
}

type apiErrorDetail struct {
	Code      string         `json:"code"`
	Message   string         `json:"message"`
	Retryable bool           `json:"retryable"`
	Details   map[string]any `json:"details,omitempty"`
}

// Handler returns the HTTP handler for /api/v1 endpoints. Unmatched /api/ routes
// return structured JSON 404 instead of falling back to any SPA HTML.
func (a *App) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/health", a.handleHealth)
	mux.HandleFunc("GET /api/v1/config", a.handleGetConfig)
	mux.HandleFunc("PUT /api/v1/config", a.handlePutConfig)
	mux.HandleFunc("GET /api/v1/models", a.handleGetModels)
	mux.HandleFunc("POST /api/v1/models/refresh", a.handleRefreshModels)
	mux.HandleFunc("GET /api/v1/decisions/models", a.handleGetDecisionModels)
	mux.HandleFunc("GET /api/v1/fs/directories", a.handleListDirectories)
	mux.HandleFunc("GET /api/v1/tools", a.handleListTools)
	mux.HandleFunc("GET /api/v1/mcp/servers", a.handleMCP)
	mux.HandleFunc("POST /api/v1/mcp/servers/{id}/{action}", a.handleMCP)

	// Personas & Characters
	mux.HandleFunc("GET /api/v1/personas", a.handleListPersonas)
	mux.HandleFunc("POST /api/v1/personas", a.handleCreatePersona)
	mux.HandleFunc("PATCH /api/v1/personas/{id}", a.handlePatchPersona)
	mux.HandleFunc("DELETE /api/v1/personas/{id}", a.handleDeletePersona)

	mux.HandleFunc("GET /api/v1/characters", a.handleListCharacters)
	mux.HandleFunc("POST /api/v1/characters", a.handleCreateCharacter)
	mux.HandleFunc("GET /api/v1/characters/{id}", a.handleGetCharacter)
	mux.HandleFunc("PATCH /api/v1/characters/{id}", a.handlePatchCharacter)
	mux.HandleFunc("DELETE /api/v1/characters/{id}", a.handleDeleteCharacter)

	// Rooms, Messages, Turns, Intercept, SSE Stream, Memories
	mux.HandleFunc("GET /api/v1/rooms", a.handleListRooms)
	mux.HandleFunc("POST /api/v1/rooms", a.handleCreateRoom)
	mux.HandleFunc("GET /api/v1/rooms/{id}", a.handleGetRoom)
	mux.HandleFunc("PATCH /api/v1/rooms/{id}", a.handlePatchRoom)
	mux.HandleFunc("DELETE /api/v1/rooms/{id}", a.handleDeleteRoom)
	mux.HandleFunc("GET /api/v1/rooms/{id}/messages", a.handleListMessages)
	mux.HandleFunc("GET /api/v1/rooms/{id}/file-changes", a.handleRoomFileChanges)
	mux.HandleFunc("POST /api/v1/rooms/{id}/turns", a.handleSubmitTurn)
	mux.HandleFunc("POST /api/v1/rooms/{id}/turns/{turnId}/retry", a.handleRetryTurn)
	mux.HandleFunc("POST /api/v1/rooms/{id}/intercept", a.handleInterceptTurn)
	mux.HandleFunc("GET /api/v1/rooms/{id}/stream", a.handleRoomStream)
	mux.HandleFunc("GET /api/v1/rooms/{id}/memories", a.handleRoomMemories)
	mux.HandleFunc("POST /api/v1/rooms/{id}/compact", a.handleCompactRoom)
	mux.HandleFunc("GET /api/v1/rooms/{id}/usage", a.handleRoomUsage)
	mux.HandleFunc("GET /api/v1/usage", a.handleUsage)

	// Approvals, Questions, Knowledge, Skills, Media, Artifacts, Reindex
	mux.HandleFunc("POST /api/v1/rooms/{id}/approvals/{invocationId}", a.handleResolveApproval)
	mux.HandleFunc("POST /api/v1/rooms/{id}/questions/{questionId}", a.handleResolveQuestion)
	mux.HandleFunc("GET /api/v1/knowledge", a.handleListKnowledge)
	mux.HandleFunc("POST /api/v1/knowledge", a.handleCreateKnowledge)
	mux.HandleFunc("PATCH /api/v1/knowledge/{id}", a.handlePatchKnowledge)
	mux.HandleFunc("DELETE /api/v1/knowledge/{id}", a.handleDeleteKnowledge)
	mux.HandleFunc("POST /api/v1/knowledge/search", a.handleSearchKnowledge)
	mux.HandleFunc("GET /api/v1/skills", a.handleListSkills)
	mux.HandleFunc("POST /api/v1/media", a.handleUploadMedia)
	mux.HandleFunc("GET /api/v1/media/{id}", a.handleGetMedia)
	mux.HandleFunc("POST /api/v1/audio/transcriptions", a.handleTranscribeAudio)
	mux.HandleFunc("POST /api/v1/audio/models", a.handleListASRModels)
	mux.HandleFunc("GET /api/v1/artifacts/{id}", a.handleGetArtifact)
	mux.HandleFunc("GET /api/v1/storage/loom/stats", a.handleLoomStats)
	mux.HandleFunc("POST /api/v1/storage/loom/gc", a.handleLoomGC)
	mux.HandleFunc("POST /api/v1/storage/reindex", a.handleReindex)

	return a.serveSPAOrAPI(mux, false)
}

// MobileHandler returns a Rooms-only HTTP handler for the external Mobile Web
// listener. It forces mobile mode on the embedded SPA and excludes administrative,
// configuration, character/persona mutation, and knowledge routes.
func (a *App) MobileHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/health", a.handleMobileHealth)
	mux.HandleFunc("GET /api/v1/models", a.handleGetModels)
	mux.HandleFunc("GET /api/v1/decisions/models", a.handleGetDecisionModels)
	mux.HandleFunc("GET /api/v1/fs/directories", a.handleListDirectories)

	mux.HandleFunc("GET /api/v1/personas", a.handleListPersonas)
	mux.HandleFunc("GET /api/v1/characters", a.handleListCharacters)
	mux.HandleFunc("GET /api/v1/characters/{id}", a.handleGetCharacter)

	mux.HandleFunc("GET /api/v1/rooms", a.handleListRooms)
	mux.HandleFunc("POST /api/v1/rooms", a.handleCreateRoom)
	mux.HandleFunc("GET /api/v1/rooms/{id}", a.handleGetRoom)
	mux.HandleFunc("PATCH /api/v1/rooms/{id}", a.handlePatchRoom)
	mux.HandleFunc("DELETE /api/v1/rooms/{id}", a.handleDeleteRoom)
	mux.HandleFunc("GET /api/v1/rooms/{id}/messages", a.handleListMessages)
	mux.HandleFunc("POST /api/v1/rooms/{id}/turns", a.handleSubmitTurn)
	mux.HandleFunc("POST /api/v1/rooms/{id}/turns/{turnId}/retry", a.handleRetryTurn)
	mux.HandleFunc("POST /api/v1/rooms/{id}/intercept", a.handleInterceptTurn)
	mux.HandleFunc("GET /api/v1/rooms/{id}/stream", a.handleRoomStream)
	mux.HandleFunc("GET /api/v1/rooms/{id}/memories", a.handleRoomMemories)
	mux.HandleFunc("POST /api/v1/rooms/{id}/compact", a.handleCompactRoom)
	mux.HandleFunc("GET /api/v1/rooms/{id}/usage", a.handleRoomUsage)

	mux.HandleFunc("POST /api/v1/rooms/{id}/approvals/{invocationId}", a.handleResolveApproval)
	mux.HandleFunc("POST /api/v1/rooms/{id}/questions/{questionId}", a.handleResolveQuestion)
	mux.HandleFunc("GET /api/v1/media/{id}", a.handleGetMedia)
	mux.HandleFunc("POST /api/v1/audio/transcriptions", a.handleTranscribeAudio)
	mux.HandleFunc("GET /api/v1/artifacts/{id}", a.handleGetArtifact)

	return a.serveSPAOrAPI(mux, true)
}

func (a *App) serveSPAOrAPI(mux *http.ServeMux, forceMobile bool) http.Handler {
	distFS, hasUI := web.DistFS()
	var fileServer http.Handler
	if hasUI {
		fileServer = http.FileServerFS(distFS)
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqID := strings.TrimSpace(r.Header.Get("X-Request-ID"))
		if _, err := uuid.Parse(reqID); err != nil {
			reqID = uuid.NewString()
		}
		w.Header().Set("X-Request-ID", reqID)

		if strings.HasPrefix(r.URL.Path, "/api/") {
			_, pattern := mux.Handler(r)
			if pattern == "" {
				writeError(w, http.StatusNotFound, "not_found", "API endpoint not found", false, nil)
				return
			}
			mux.ServeHTTP(w, r)
			return
		}
		if !hasUI {
			writeError(w, http.StatusNotFound, "not_found", "frontend assets are not yet built", false, nil)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed", false, nil)
			return
		}
		clean := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if clean == "" || (forceMobile && clean == "index.html") {
			serveEmbeddedIndex(w, distFS, forceMobile)
			return
		}
		if info, err := fs.Stat(distFS, clean); err == nil && !info.IsDir() {
			if strings.HasPrefix(clean, "assets/") || strings.HasPrefix(clean, "vad/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			} else if clean == "index.html" {
				w.Header().Set("Cache-Control", "no-cache")
			}
			switch strings.ToLower(path.Ext(clean)) {
			case ".wasm":
				w.Header().Set("Content-Type", "application/wasm")
			case ".mjs":
				w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
			case ".onnx":
				w.Header().Set("Content-Type", "application/octet-stream")
			}
			fileServer.ServeHTTP(w, r)
			return
		}
		if strings.Contains(path.Base(clean), ".") {
			http.NotFound(w, r)
			return
		}
		serveEmbeddedIndex(w, distFS, forceMobile)
	})
}

func serveEmbeddedIndex(w http.ResponseWriter, distFS fs.FS, forceMobile bool) {
	data, err := fs.ReadFile(distFS, "index.html")
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "frontend index.html unavailable", false, nil)
		return
	}
	if forceMobile {
		const metaTag = `<meta name="q-ui-mode" content="mobile" />`
		html := string(data)
		if idx := strings.Index(strings.ToLower(html), "</head>"); idx >= 0 {
			html = html[:idx] + "  " + metaTag + "\n  " + html[idx:]
		} else {
			html = metaTag + "\n" + html
		}
		data = []byte(html)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (a *App) buildHealthPayload(ctx *http.Request) map[string]any {
	c := ctx.Context()
	rdbStatus := "ready"
	if a.rdb == nil || a.rdb.Ping(c) != nil {
		rdbStatus = "degraded"
	}
	searchStatus := "ready"
	if a.search == nil {
		searchStatus = "degraded"
	} else if _, _, err := a.search.Counts(c); err != nil {
		searchStatus = "degraded"
	}
	blobStatus := "ready"
	if a.blob == nil {
		blobStatus = "degraded"
	}

	a.providerMu.RLock()
	degradedReason := a.degradedReason
	a.providerMu.RUnlock()
	if a.mcp != nil {
		for _, st := range a.mcp.Status() {
			if st.Error != "" {
				if degradedReason != "" {
					degradedReason += "; "
				}
				degradedReason += "mcp(" + st.ID + "): " + st.Error
			}
		}
	}

	overall := "ready"
	if rdbStatus != "ready" || searchStatus != "ready" || blobStatus != "ready" || degradedReason != "" {
		overall = "degraded"
	}
	cfg := a.currentConfig()
	resp := map[string]any{
		"status": overall,
		"rdb":    rdbStatus,
		"search": searchStatus,
		"blob":   blobStatus,
		"asr": map[string]any{
			"enabled":         cfg.ASR.Enabled && a.currentTranscriber() != nil,
			"voice_send_mode": cfg.ASR.VoiceSendMode,
			"vad_mode":        cfg.ASR.VADMode,
			"silence_ms":      cfg.ASR.SilenceMS,
		},
	}
	if a.workSession != "" {
		resp["work_session"] = a.workSession
	}
	if degradedReason != "" {
		resp["reason"] = degradedReason
	}
	return resp
}

func (a *App) handleHealth(w http.ResponseWriter, r *http.Request) {
	resp := a.buildHealthPayload(r)
	resp["mobile_web"] = a.MobileWebStatus()
	resp["gateway"] = a.publicGateway.status()
	if ds := a.DesktopStatus(); ds.Managed {
		resp["desktop"] = ds
	}
	writeJSON(w, http.StatusOK, resp)
}

func (a *App) handleMobileHealth(w http.ResponseWriter, r *http.Request) {
	resp := a.buildHealthPayload(r)
	resp["ui_mode"] = "mobile"
	writeJSON(w, http.StatusOK, resp)
}

func (a *App) handleGetConfig(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, a.currentConfig().Redact())
}

func (a *App) handlePutConfig(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_input", "failed to read request body", false, nil)
		return
	}
	next, err := config.Parse(body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_input", err.Error(), false, nil)
		return
	}
	a.applyMu.Lock()
	prev := a.currentConfig()
	if err := next.RestoreMCPEnv(prev); err != nil {
		a.applyMu.Unlock()
		writeError(w, 400, "invalid_input", err.Error(), false, nil)
		return
	}
	if !sameMCPServers(prev.Tools.MCPServers, next.Tools.MCPServers) && !localMCPAdmin(r) {
		a.applyMu.Unlock()
		writeError(w, 403, "forbidden", "MCP configuration requires a local same-origin request", false, nil)
		return
	}
	// The settings UI sends the redacted GET snapshot back on listener edits.
	// Preserve inline credentials only if the provider list is unchanged.
	if sameJSONConfig(next.LLM.Providers, prev.Redact().LLM.Providers) {
		next.LLM.Providers = prev.LLM.Providers
	}
	if err := config.Save(a.configPath, next); err != nil {
		a.applyMu.Unlock()
		writeError(w, http.StatusInternalServerError, "internal", "failed to save config", true, nil)
		return
	}
	if a.watcher != nil {
		a.watcher.Update(next)
	}
	a.applyConfigChangeLocked(r.Context(), prev, next)
	a.applyMu.Unlock()

	restartFields := config.DiffRestartRequired(prev, next)
	if restartFields == nil {
		restartFields = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"applied":                 true,
		"restart_required_fields": restartFields,
	})
}

func (a *App) handleGetModels(w http.ResponseWriter, r *http.Request) {
	models, err := a.listModels(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", err.Error(), true, nil)
		return
	}
	cfg := a.currentConfig()
	type modelProvider struct {
		ID      string `json:"id"`
		Prefix  string `json:"prefix"`
		Type    string `json:"type"`
		Enabled bool   `json:"enabled"`
	}
	providers := make([]modelProvider, 0, len(cfg.LLM.Providers))
	for _, provider := range cfg.LLM.Providers {
		if provider.Enabled {
			prefix := provider.Prefix
			if prefix == "" {
				prefix = provider.ID
			}
			providers = append(providers, modelProvider{ID: provider.ID, Prefix: prefix, Type: provider.Type, Enabled: provider.Enabled})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"models":        models,
		"default_roles": cfg.LLM.Roles,
		"providers":     providers,
	})
}

func (a *App) handleRefreshModels(w http.ResponseWriter, r *http.Request) {
	models, err := a.refreshModels(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", err.Error(), true, nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"refreshed_at": time.Now().UTC().UnixMilli(),
		"count":        len(models),
	})
}

func (a *App) handleGetDecisionModels(w http.ResponseWriter, _ *http.Request) {
	models, def := a.listDecisionModels()
	writeJSON(w, http.StatusOK, map[string]any{
		"models":           models,
		"default_model_id": def,
	})
}

func decodeJSONBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	body, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_input", "failed to read request body", false, nil)
		return false
	}
	if err := json.Unmarshal(body, dst); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_input", err.Error(), false, nil)
		return false
	}
	return true
}

func writeDomainError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, storage.ErrNotFound), errors.Is(err, runtime.ErrRoomNotFound), errors.Is(err, runtime.ErrTurnNotFound), errors.Is(err, runtime.ErrInvocationNotFound), errors.Is(err, runtime.ErrQuestionNotFound):
		writeError(w, http.StatusNotFound, "not_found", err.Error(), false, nil)
	case errors.Is(err, runtime.ErrRoomBusy):
		writeError(w, http.StatusConflict, "session_busy", err.Error(), true, nil)
	case errors.Is(err, runtime.ErrIdempotencyConflict), errors.Is(err, runtime.ErrTurnNotRetryable), errors.Is(err, runtime.ErrNotAwaiting):
		writeError(w, http.StatusConflict, "conflict", err.Error(), false, nil)
	case errors.Is(err, storage.ErrConflict):
		writeError(w, http.StatusConflict, "version_conflict", err.Error(), false, nil)
	case errors.Is(err, runtime.ErrInvalidInput), errors.Is(err, storage.ErrInvalidInput), errors.Is(err, knowledge.ErrInvalidInput):
		writeError(w, http.StatusBadRequest, "invalid_input", err.Error(), false, nil)
	case errors.Is(err, storage.ErrUnavailable):
		writeError(w, http.StatusServiceUnavailable, "unavailable", err.Error(), true, nil)
	default:
		writeError(w, http.StatusInternalServerError, "internal", err.Error(), true, nil)
	}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, code, message string, retryable bool, details map[string]any) {
	writeJSON(w, status, apiErrorBody{
		Error: apiErrorDetail{
			Code:      code,
			Message:   message,
			Retryable: retryable,
			Details:   details,
		},
	})
}
