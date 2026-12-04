package main

import (
	"embed"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"strings"

	"github.com/snowmerak/q/v2/pkg/app/config"
	"github.com/snowmerak/q/v2/web"
)

//go:embed launcher/*
var launcherAssets embed.FS

func launcherHandler(sessions *desktopSessions, open func(string, *sessionRun)) http.Handler {
	mux := http.NewServeMux()
	assets, err := fs.Sub(launcherAssets, "launcher")
	if err != nil {
		panic(err)
	}
	mux.Handle("GET /", http.FileServerFS(assets))
	mux.HandleFunc("GET /icon.png", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(appIconBytes())
	})
	mux.HandleFunc("GET /theme.css", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		_, _ = io.WriteString(w, web.ThemeCSS())
	})
	mux.HandleFunc("GET /work-sessions", func(w http.ResponseWriter, r *http.Request) {
		statuses, err := sessions.list()
		if err != nil {
			launcherError(w, http.StatusInternalServerError, err)
			return
		}
		launcherJSON(w, http.StatusOK, statuses)
	})
	mux.HandleFunc("POST /work-sessions", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			ID     string `json:"id"`
			Listen string `json:"listen"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&input); err != nil {
			launcherError(w, http.StatusBadRequest, errors.New("enter a work-session name and an optional listen address"))
			return
		}
		if err := config.CreateWorkSession(sessions.root, strings.TrimSpace(input.ID), input.Listen); err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, os.ErrExist) {
				status = http.StatusConflict
			}
			launcherError(w, status, err)
			return
		}
		w.WriteHeader(http.StatusCreated)
	})
	mux.HandleFunc("POST /work-sessions/{id}/run", func(w http.ResponseWriter, r *http.Request) {
		if err := sessions.start(r.PathValue("id"), ""); err != nil {
			launcherError(w, http.StatusConflict, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /work-sessions/{id}/stop", func(w http.ResponseWriter, r *http.Request) {
		if err := sessions.stop(r.PathValue("id")); err != nil {
			launcherError(w, http.StatusInternalServerError, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /work-sessions/{id}/open", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		run := sessions.running(id)
		if run == nil {
			launcherError(w, http.StatusConflict, errors.New("run this session before opening its window"))
			return
		}
		open(id, run)
		w.WriteHeader(http.StatusNoContent)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; form-action 'self'; base-uri 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.Method == http.MethodPost && r.Header.Get("X-Q-Launcher") != "1" {
			launcherError(w, http.StatusForbidden, errors.New("use the Q work-session window to change sessions"))
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func launcherJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func launcherError(w http.ResponseWriter, status int, err error) {
	launcherJSON(w, status, map[string]string{"error": err.Error()})
}
