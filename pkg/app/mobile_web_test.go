package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/snowmerak/q/v2/pkg/app"
	"github.com/snowmerak/q/v2/pkg/app/config"
	"github.com/snowmerak/q/v2/web"
)

func reserveFreePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve free port: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func TestMobileHandlerRoutingAndHTMLInjection(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	a, err := app.Open(ctx, app.Options{DataDir: dataDir, ListenOverride: "127.0.0.1:0"})
	if err != nil {
		t.Fatalf("app.Open: %v", err)
	}
	defer func() { _ = a.Close(ctx) }()

	mh := a.MobileHandler()

	for _, allowed := range []string{"/api/v1/rooms", "/api/v1/fs/directories", "/api/v1/health"} {
		rec := httptest.NewRecorder()
		mh.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, allowed, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 on mobile route %s, got %d body=%s", allowed, rec.Code, rec.Body.String())
		}
	}

	// Verify /api/v1/health on mobile returns minimal payload without mobile_web/desktop config details.
	healthRec := httptest.NewRecorder()
	mh.ServeHTTP(healthRec, httptest.NewRequest(http.MethodGet, "/api/v1/health", nil))
	var healthPayload map[string]any
	if err := json.Unmarshal(healthRec.Body.Bytes(), &healthPayload); err != nil {
		t.Fatalf("decode mobile health: %v", err)
	}
	if healthPayload["ui_mode"] != "mobile" {
		t.Fatalf("expected ui_mode=mobile, got %+v", healthPayload)
	}
	if _, leaked := healthPayload["mobile_web"]; leaked {
		t.Fatalf("expected mobile health not to include mobile_web status, got %+v", healthPayload)
	}

	// Excluded admin/config/knowledge/character-mutation endpoints must return 404.
	excluded := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/v1/config"},
		{http.MethodPut, "/api/v1/config"},
		{http.MethodPost, "/api/v1/characters"},
		{http.MethodPost, "/api/v1/personas"},
		{http.MethodGet, "/api/v1/knowledge"},
		{http.MethodPost, "/api/v1/storage/reindex"},
		{http.MethodPost, "/api/v1/media"},
	}
	for _, tc := range excluded {
		rec := httptest.NewRecorder()
		mh.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("expected 404 on excluded mobile route %s %s, got %d body=%s", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}

	if _, hasUI := web.DistFS(); hasUI {
		for _, pagePath := range []string{"/", "/m", "/index.html"} {
			rec := httptest.NewRecorder()
			mh.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, pagePath, nil))
			if rec.Code != http.StatusOK {
				t.Fatalf("expected 200 for %s, got %d", pagePath, rec.Code)
			}
			body := rec.Body.String()
			if !strings.Contains(body, `<meta name="q-ui-mode" content="mobile" />`) {
				t.Fatalf("expected injected mobile meta tag in %s, got: %s", pagePath, body)
			}
		}
	}
}

func TestMobileWebHotReloadLifecycle(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	dataDir := t.TempDir()
	a, err := app.Open(ctx, app.Options{DataDir: dataDir, ListenOverride: "127.0.0.1:0"})
	if err != nil {
		t.Fatalf("app.Open: %v", err)
	}
	defer func() { _ = a.Close(context.Background()) }()

	mainAddr, serveErrCh, err := a.StartAsync(ctx)
	if err != nil {
		t.Fatalf("StartAsync: %v", err)
	}
	mainBase := "http://" + mainAddr

	if st := a.MobileWebStatus(); st.Running {
		t.Fatalf("expected mobile web initially stopped, got %+v", st)
	}

	putCfg := func(cfg config.Config) {
		t.Helper()
		raw, _ := json.Marshal(cfg)
		req, _ := http.NewRequest(http.MethodPut, mainBase+"/api/v1/config", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("PUT /api/v1/config: %v", err)
		}
		defer func() { _ = resp.Body.Close() }()
		body, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("PUT /api/v1/config status=%d body=%s", resp.StatusCode, string(body))
		}
		var parsed struct {
			Applied               bool     `json:"applied"`
			RestartRequiredFields []string `json:"restart_required_fields"`
		}
		if err := json.Unmarshal(body, &parsed); err != nil {
			t.Fatalf("decode put config: %v", err)
		}
		if !parsed.Applied || len(parsed.RestartRequiredFields) != 0 {
			t.Fatalf("expected mobile_web hot-reload without restart fields, got %+v", parsed)
		}
	}

	// 1. Enable on port1.
	port1 := reserveFreePort(t)
	cfg1 := a.CurrentConfig()
	cfg1.Server.MobileWeb = config.MobileWebConfig{
		Enabled:  true,
		ListenIP: "127.0.0.1",
		Port:     port1,
	}
	putCfg(cfg1)

	st := a.MobileWebStatus()
	if !st.Running || st.Port != port1 || len(st.URLs) == 0 {
		t.Fatalf("expected mobile web running on port %d, got %+v", port1, st)
	}
	mobileResp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/api/v1/rooms", port1))
	if err != nil {
		t.Fatalf("GET mobile /api/v1/rooms on port1: %v", err)
	}
	_ = mobileResp.Body.Close()
	if mobileResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on port1 /api/v1/rooms, got %d", mobileResp.StatusCode)
	}

	// Health endpoint must expose mobile_web status.
	healthResp, err := http.Get(mainBase + "/api/v1/health")
	if err != nil {
		t.Fatalf("GET main /api/v1/health: %v", err)
	}
	var healthBody struct {
		MobileWeb app.MobileWebStatus `json:"mobile_web"`
	}
	_ = json.NewDecoder(healthResp.Body).Decode(&healthBody)
	_ = healthResp.Body.Close()
	if !healthBody.MobileWeb.Running || healthBody.MobileWeb.Port != port1 {
		t.Fatalf("expected /api/v1/health mobile_web running on %d, got %+v", port1, healthBody.MobileWeb)
	}

	// 2. Switch live to port2.
	port2 := reserveFreePort(t)
	cfg2 := a.CurrentConfig()
	cfg2.Server.MobileWeb = config.MobileWebConfig{
		Enabled:  true,
		ListenIP: "127.0.0.1",
		Port:     port2,
	}
	putCfg(cfg2)

	if st := a.MobileWebStatus(); !st.Running || st.Port != port2 {
		t.Fatalf("expected mobile web switched to port %d, got %+v", port2, st)
	}
	clientShort := &http.Client{Timeout: 500 * time.Millisecond}
	if resp, err := clientShort.Get(fmt.Sprintf("http://127.0.0.1:%d/api/v1/rooms", port1)); err == nil {
		_ = resp.Body.Close()
		t.Fatalf("expected old port1 %d to stop listening", port1)
	}
	resp2, err := clientShort.Get(fmt.Sprintf("http://127.0.0.1:%d/api/v1/rooms", port2))
	if err != nil {
		t.Fatalf("GET port2 /api/v1/rooms: %v", err)
	}
	_ = resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on port2, got %d", resp2.StatusCode)
	}

	// 3. Open an active mobile SSE stream, then disable mobile_web live and confirm prompt shutdown.
	roomsRec := httptest.NewRecorder()
	a.Handler().ServeHTTP(roomsRec, httptest.NewRequest(http.MethodGet, "/api/v1/rooms", nil))
	if roomsRec.Code != http.StatusOK {
		t.Fatalf("list rooms status=%d", roomsRec.Code)
	}
	sseReq, err := http.NewRequest(http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/api/v1/rooms/missing/stream", port2), nil)
	if err != nil {
		t.Fatal(err)
	}
	sseResp, err := (&http.Client{}).Do(sseReq)
	if err != nil && err != http.ErrServerClosed {
		// Even a 404 or open stream is fine; open a real room stream below.
		t.Logf("missing stream status err=%v", err)
	}
	if sseResp != nil {
		_ = sseResp.Body.Close()
	}

	// Create a room so we can hold an actual open SSE stream while disabling mobile_web.
	pCreateBody := []byte(`{"name":"User"}`)
	pResp, err := http.Post(mainBase+"/api/v1/personas", "application/json", bytes.NewReader(pCreateBody))
	if err != nil {
		t.Fatal(err)
	}
	var persona struct{ ID string `json:"id"` }
	_ = json.NewDecoder(pResp.Body).Decode(&persona)
	_ = pResp.Body.Close()

	cResp, err := http.Post(mainBase+"/api/v1/characters", "application/json", bytes.NewReader([]byte(`{"name":"Bot","system_prompt":"hi"}`)))
	if err != nil {
		t.Fatal(err)
	}
	var char struct{ ID string `json:"id"` }
	_ = json.NewDecoder(cResp.Body).Decode(&char)
	_ = cResp.Body.Close()

	rPayload, _ := json.Marshal(map[string]any{
		"title":         "SSE Room",
		"mode":          "direct",
		"persona_id":    persona.ID,
		"character_ids": []string{char.ID},
	})
	rResp, err := http.Post(mainBase+"/api/v1/rooms", "application/json", bytes.NewReader(rPayload))
	if err != nil {
		t.Fatal(err)
	}
	var createdRoom struct {
		Room struct {
			ID string `json:"id"`
		} `json:"room"`
	}
	_ = json.NewDecoder(rResp.Body).Decode(&createdRoom)
	_ = rResp.Body.Close()

	streamResp, err := (&http.Client{}).Get(fmt.Sprintf("http://127.0.0.1:%d/api/v1/rooms/%s/stream", port2, createdRoom.Room.ID))
	if err != nil {
		t.Fatalf("open mobile SSE stream: %v", err)
	}
	defer func() { _ = streamResp.Body.Close() }()

	cfg3 := a.CurrentConfig()
	cfg3.Server.MobileWeb.Enabled = false
	disableStart := time.Now()
	putCfg(cfg3)
	if elapsed := time.Since(disableStart); elapsed > 4*time.Second {
		t.Fatalf("disabling mobile_web stalled with open SSE stream (%v)", elapsed)
	}

	if st := a.MobileWebStatus(); st.Running {
		t.Fatalf("expected mobile web stopped after disable, got %+v", st)
	}
	if resp, err := clientShort.Get(fmt.Sprintf("http://127.0.0.1:%d/api/v1/rooms", port2)); err == nil {
		_ = resp.Body.Close()
		t.Fatalf("expected port2 %d to stop after disable", port2)
	}

	cancel()
	select {
	case serveErr := <-serveErrCh:
		if serveErr != nil {
			t.Fatalf("StartAsync exited with error: %v", serveErr)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for StartAsync shutdown")
	}
}
