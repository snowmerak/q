package app

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/snowmerak/q/v2/internal/providerenv"
	"github.com/snowmerak/q/v2/pkg/task"
)

const maxASRUPLOADBytes int64 = 25 << 20

func (a *App) handleTranscribeAudio(w http.ResponseWriter, r *http.Request) {
	tr := a.currentTranscriber()
	if tr == nil {
		writeError(w, http.StatusServiceUnavailable, "asr_not_configured", "ASR transcription is not configured or currently disabled", false, nil)
		return
	}

	cfg := a.currentConfig()
	maxBytes := cfg.Storage.Blob.MaxUploadBytes
	if maxBytes <= 0 || maxBytes > maxASRUPLOADBytes {
		maxBytes = maxASRUPLOADBytes
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxBytes+(1<<20))
	if err := r.ParseMultipartForm(min(maxBytes, 8<<20)); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_input", "invalid multipart audio upload: "+err.Error(), false, nil)
		return
	}
	if form := r.MultipartForm; form != nil {
		defer func() {
			if err := form.RemoveAll(); err != nil {
				a.logger.Warn("remove temporary asr upload files", "error", err)
			}
		}()
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_input", "form field \"file\" is required", false, nil)
		return
	}
	defer func() { _ = file.Close() }()

	audioBytes, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_input", "failed to read uploaded audio", false, nil)
		return
	}
	if int64(len(audioBytes)) > maxBytes {
		writeError(w, http.StatusBadRequest, "invalid_input", "uploaded audio exceeds size limit", false, nil)
		return
	}
	if len(audioBytes) == 0 {
		writeError(w, http.StatusBadRequest, "invalid_input", "uploaded audio is empty", false, nil)
		return
	}

	filename := filepath.Base(strings.TrimSpace(header.Filename))
	if filename == "" || filename == "." || filename == string(filepath.Separator) {
		filename = "speech.wav"
	}

	res, err := tr.Transcribe(r.Context(), task.TranscribeRequest{
		Filename: filename,
		Audio:    audioBytes,
		Language: strings.TrimSpace(r.FormValue("language")),
		Prompt:   strings.TrimSpace(r.FormValue("prompt")),
	})
	if err != nil {
		writeError(w, http.StatusBadGateway, "asr_upstream_error", err.Error(), true, nil)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (a *App) handleListASRModels(w http.ResponseWriter, r *http.Request) {
	cfg := a.currentConfig()
	reqCfg := cfg.ASR

	var body struct {
		ProviderID *string `json:"provider_id"`
		BaseURL    *string `json:"base_url"`
		APIKeyEnv  *string `json:"api_key_env"`
	}
	if r.Body != nil {
		decErr := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&body)
		if decErr != nil && !errors.Is(decErr, io.EOF) {
			writeError(w, http.StatusBadRequest, "invalid_input", "invalid JSON request body", false, nil)
			return
		}
		if decErr == nil {
			if body.ProviderID != nil {
				reqCfg.ProviderID = strings.TrimSpace(*body.ProviderID)
			}
			if body.BaseURL != nil {
				reqCfg.BaseURL = strings.TrimSpace(*body.BaseURL)
			}
			if body.APIKeyEnv != nil {
				reqCfg.APIKeyEnv = strings.TrimSpace(*body.APIKeyEnv)
			}
		}
	}

	models, err := fetchASRModels(r.Context(), reqCfg, cfg.LLM.Providers, providerenv.Getenv)
	if err != nil {
		if errors.Is(err, errASRInvalidInput) {
			writeError(w, http.StatusBadRequest, "invalid_input", err.Error(), false, nil)
			return
		}
		writeError(w, http.StatusBadGateway, "asr_upstream_error", err.Error(), true, nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"models": models})
}
