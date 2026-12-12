package app

import (
	"io"
	"net/http"
	"path/filepath"
	"strings"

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
