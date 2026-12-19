package app

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/snowmerak/q/v2/pkg/app/config"
	"github.com/snowmerak/q/v2/pkg/task"
)

// An empty list is omitted by the config API. It round-trips as nil.
func sameMCPServers(a, b []config.MCPServerConfig) bool {
	return len(a) == 0 && len(b) == 0 || sameJSONConfig(a, b)
}

func localMCPAdmin(r *http.Request) bool {
	peer, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || !net.ParseIP(peer).IsLoopback() {
		return false
	}
	host := r.Host
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	if !strings.EqualFold(host, "localhost") && !net.ParseIP(strings.Trim(host, "[]")).IsLoopback() {
		return false
	}
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
		return false
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		u, err := url.Parse(origin)
		scheme := "http"
		if r.TLS != nil {
			scheme = "https"
		}
		if err != nil || u.Scheme != scheme || !strings.EqualFold(u.Host, r.Host) || u.User != nil {
			return false
		}
	}
	return true
}

func (a *App) handleMCP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !localMCPAdmin(r) {
		writeError(w, 403, "forbidden", "MCP management requires a local same-origin request", false, nil)
		return
	}
	if r.Method != "POST" {
		writeJSON(w, 200, map[string]any{"servers": a.mcp.Status()})
		return
	}
	if r.Header.Get("X-Q-MCP") != "1" {
		writeError(w, 403, "forbidden", "Missing MCP management header", false, nil)
		return
	}
	var req struct {
		Server *config.MCPServerConfig `json:"server"`
		Values map[string]string       `json:"values"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&req) != nil || decoder.Decode(new(any)) != io.EOF || req.Server == nil {
		writeError(w, 400, "invalid_input", "Expected saved MCP server reference", false, nil)
		return
	}
	action := r.PathValue("action")
	if err := a.mcp.Action(r.Context(), r.PathValue("id"), action, req.Server, req.Values); err != nil {
		code := task.MCPActionError(err)
		status := 400
		if code == "server_changed" {
			status = 409
		}
		if code == "credential_store_unavailable" {
			status = 503
		}
		writeError(w, status, code, "MCP operation failed", false, nil)
		return
	}
	status := 200
	if action == "login" {
		status = 202
	}
	writeJSON(w, status, map[string]any{"servers": a.mcp.Status()})
}
