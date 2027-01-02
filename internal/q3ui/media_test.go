package q3ui

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestMultipartChatAndDeletion(t *testing.T) {
	s := fixture(t, replies{{Content: "ok"}})
	a := run(t, s, request{Action: "create", Text: "A"}).(data)["Agent"].(string)
	h := s.handler(http.NotFoundHandler())
	for _, valid := range []bool{false, true} {
		var b bytes.Buffer
		mw := multipart.NewWriter(&b)
		req, _ := json.Marshal(request{Action: "send", Agent: a})
		if err := mw.WriteField("request", string(req)); err != nil {
			t.Fatal(err)
		}
		p, err := mw.CreateFormFile("file", "화면.png")
		if err != nil {
			t.Fatal(err)
		}
		if valid {
			if err := png.Encode(p, image.NewGray(image.Rect(0, 0, 3000, 1200))); err != nil {
				t.Fatal(err)
			}
			p, err = mw.CreateFormFile("file", "track.wav")
			if err != nil {
				t.Fatal(err)
			}
			_, _ = p.Write(append([]byte("RIFF0000WAVEfmt "), make([]byte, 3<<20)...))
		} else {
			_, _ = p.Write([]byte("not a real image"))
		}
		if err = mw.Close(); err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("POST", "http://"+s.host+"/api", &b)
		r.Header.Set("Origin", "http://"+s.host)
		r.Header.Set("Authorization", "Bearer "+s.key)
		r.Header.Set("Content-Type", mw.FormDataContentType())
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if !valid {
			if w.Code != 400 {
				t.Fatal(w.Code)
			}
			continue
		}
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		st := until(t, s, func(st status) bool { return !st.Busy })
		v := run(t, s, request{Action: "view", Agent: a, Session: st.Session}).(view)
		if len(v.Messages) != 2 || len(v.Messages[0].Attachments) != 2 || v.Sessions[0].Title != "화면.png" {
			t.Fatalf("history %+v", v.Messages)
		}
		dir := filepath.Join(s.dir, "attachments", a, st.Session)
		raw, err := os.ReadFile(filepath.Join(dir, v.Messages[0].Attachments[0].ID))
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := png.DecodeConfig(bytes.NewReader(raw))
		if err != nil || cfg.Width != 2048 {
			t.Fatal(cfg, err)
		}
		run(t, s, request{Action: "deleteSession", Agent: a, Session: st.Session})
		until(t, s, func(st status) bool { return !st.Busy })
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Fatal("session files not deleted", err)
		}
	}
}
