package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestLauncherRunsAndStopsIndependentSessions(t *testing.T) {
	sessions := newDesktopSessions(t.Context(), t.TempDir())
	t.Cleanup(sessions.close)
	type openedWindow struct {
		id  string
		run *sessionRun
	}
	opened := make(chan openedWindow, 1)
	handler := launcherHandler(sessions, func(id string, run *sessionRun) {
		opened <- openedWindow{id: id, run: run}
	})
	post := func(path, body string, status int) {
		t.Helper()
		launcherRequest(t, handler, http.MethodPost, path, body, status)
	}
	for _, id := range []string{"notes", "lab"} {
		post("/work-sessions", fmt.Sprintf(`{"id":%q}`, id), http.StatusCreated)
		if sessions.running(id) != nil {
			t.Fatalf("creation started session %q", id)
		}
		post("/work-sessions/"+id+"/run", "", http.StatusNoContent)
	}
	notes, lab := sessions.running("notes"), sessions.running("lab")
	if notes == nil || lab == nil || notes.url == lab.url || notes.app.DataDir() == lab.app.DataDir() {
		t.Fatal("expected independent running sessions")
	}
	post("/work-sessions/notes/open", "", http.StatusNoContent)
	if got := <-opened; got.id != "notes" || got.run != notes {
		t.Fatalf("opened the wrong session: %+v", got)
	}
	post("/work-sessions", `{"id":"notes"}`, http.StatusConflict)
	post("/work-sessions", `{"id":"../outside"}`, http.StatusBadRequest)

	type identified struct {
		ID string `json:"id"`
	}
	p := sessionJSON[identified](t, notes.url, http.MethodPost, "/personas", `{"name":"Writer"}`, http.StatusCreated)
	c := sessionJSON[identified](t, notes.url, http.MethodPost, "/characters", `{"name":"Editor"}`, http.StatusCreated)
	room := sessionJSON[struct{ Room identified }](t, notes.url, http.MethodPost, "/rooms",
		fmt.Sprintf(`{"title":"Notes","mode":"direct","persona_id":%q,"character_ids":[%q]}`, p.ID, c.ID), http.StatusCreated).Room
	roomPath := "/rooms/" + room.ID
	sessionJSON[any](t, lab.url, http.MethodGet, "/characters/"+c.ID, "", http.StatusNotFound)
	sessionJSON[any](t, lab.url, http.MethodGet, roomPath, "", http.StatusNotFound)

	streamReq, err := http.NewRequestWithContext(t.Context(), http.MethodGet, notes.url+"/api/v1"+roomPath+"/stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	streamClient := &http.Client{Timeout: 5 * time.Second}
	stream, err := streamClient.Do(streamReq)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Body.Close()
	reader := bufio.NewReader(stream.Body)
	if line, err := reader.ReadString('\n'); err != nil || line != ": connected\n" {
		t.Fatalf("SSE greeting = %q, %v", line, err)
	}
	post("/work-sessions/notes/stop", "", http.StatusNoContent)
	if _, err := io.ReadAll(reader); err != nil {
		t.Fatalf("SSE did not drain when its session stopped: %v", err)
	}
	if sessions.running("notes") != nil {
		t.Fatal("session is still running after Stop")
	}
	sessionJSON[any](t, lab.url, http.MethodGet, "/health", "", http.StatusOK)
	post("/work-sessions/notes/open", "", http.StatusConflict)
	post("/work-sessions/notes/run", "", http.StatusNoContent)
	notes = sessions.running("notes")
	sessionJSON[any](t, notes.url, http.MethodGet, roomPath, "", http.StatusOK)
	got := launcherRequest(t, handler, http.MethodGet, "/work-sessions", "", http.StatusOK)
	if !strings.Contains(string(got), `"id":"default","state":"stopped"`) {
		t.Fatalf("the default session should be available before first use: %s", got)
	}
}

func TestLauncherCanRetryAfterListenConflict(t *testing.T) {
	sessions := newDesktopSessions(t.Context(), t.TempDir())
	t.Cleanup(sessions.close)
	handler := launcherHandler(sessions, func(string, *sessionRun) {})
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	addr := listener.Addr().String()
	launcherRequest(t, handler, http.MethodPost, "/work-sessions", fmt.Sprintf(`{"id":"local","listen":%q}`, addr), http.StatusCreated)
	launcherRequest(t, handler, http.MethodPost, "/work-sessions/local/run", "", http.StatusConflict)
	if sessions.running("local") != nil {
		t.Fatal("port conflict left the session running")
	}
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	launcherRequest(t, handler, http.MethodPost, "/work-sessions/local/run", "", http.StatusNoContent)
	if run := sessions.running("local"); run == nil || run.url != "http://"+addr {
		t.Fatalf("session failed to run at its saved address after retry: %+v", run)
	}
}

func launcherRequest(t *testing.T, handler http.Handler, method, path, body string, status int) []byte {
	t.Helper()
	request := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	request.Header.Set("X-Q-Launcher", "1")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != status {
		t.Fatalf("%s %s = %d, want %d: %s", method, path, response.Code, status, response.Body)
	}
	return response.Body.Bytes()
}

func sessionJSON[T any](t *testing.T, url, method, path, body string, status int) T {
	t.Helper()
	request, err := http.NewRequestWithContext(t.Context(), method, url+"/api/v1"+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 5 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var result T
	if response.StatusCode != status {
		text, _ := io.ReadAll(response.Body)
		t.Fatalf("%s %s = %d, want %d: %s", method, path, response.StatusCode, status, text)
	}
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	return result
}
