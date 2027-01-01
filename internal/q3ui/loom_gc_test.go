package q3ui

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/snowmerak/q/v3/internal/q3"
	"github.com/snowmerak/q/v3/pkg/app/config"
	"github.com/snowmerak/q/v3/pkg/domain"
	llm "github.com/snowmerak/q/v3/pkg/llm"
	"github.com/snowmerak/q/v3/pkg/storage/blob/localfs"
	"github.com/snowmerak/q/v3/pkg/storage/rdb/sqlite"
	"github.com/snowmerak/q/v3/pkg/task"
)

func seedLoom(t *testing.T, s *Server, agent, project string, count int) []string {
	t.Helper()
	root := filepath.Join(s.dir, "loom", agent, q3.Scope(project))
	db, err := sqlite.Open(t.Context(), filepath.Join(root, "artifacts.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	blobs, err := localfs.Open(filepath.Join(root, "blobs"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = blobs.Close() }()
	var ids []string
	for i := range count {
		id := fmt.Sprintf("%032x", i+1)
		a := domain.Artifact{ID: id, Kind: domain.ArtifactKindLoom, BlobKey: "loom/" + id, CreatedAt: time.Now().Add(-24*time.Hour).UnixMilli() + int64(i)}
		a.ByteSize, a.SHA256, err = blobs.Put(t.Context(), a.BlobKey, strings.NewReader(strings.Repeat("x", 100)), "text/plain")
		if err != nil {
			t.Fatal(err)
		}
		switch i {
		case 1:
			a.SourceMetaJSON = `{"parent":"loom://` + ids[0] + `"}`
		case 2:
			a.Pinned = true
		case 3:
			a.CreatedAt = time.Now().UnixMilli()
		case 6:
			a.SourceMetaJSON = `{"turn_id":"pending-test"}`
		}
		if err := db.Create(t.Context(), a); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	return ids
}

func TestLoomManualGC(t *testing.T) {
	s := fixture(t, nil)
	s.cfg = config.Default()
	s.cfg.Storage.Blob.LoomGC.Disabled = true
	id := run(t, s, request{Action: "create", Text: "qa"}).(data)["Agent"].(string)
	a := s.state.Lookup(id)
	project := t.TempDir()
	ids := seedLoom(t, s, id, project, 7)
	seedLoom(t, s, id, "", 7)
	sess, err := a.Session("", project)
	if err != nil {
		t.Fatal(err)
	}
	sess.History = []llm.Message{{Role: llm.RoleTool, Content: "loom://" + ids[1]}, call("loom_read", `{"id":"`+ids[4]+`"}`)}
	a.Docs["d"] = q3.Document{Scope: q3.Scope(project), Text: "loom://" + ids[5]}
	r := request{Action: "loomGCPreview", Agent: id, Project: project}
	sess.Pending, sess.TurnID = true, "pending-test"
	if held := run(t, s, r).(task.LoomGCResult); held.ArtifactsRemoved != 0 {
		t.Fatal("lost unrecorded spill", held)
	}
	sess.Pending = false
	preview := run(t, s, r).(task.LoomGCResult)
	if preview.Protected != 6 || preview.ArtifactsRemoved != 1 || preview.BytesReclaimed != 100 {
		t.Fatal(preview)
	}
	target := filepath.Join(s.dir, "loom", id, q3.Scope(project), "blobs", "loom", ids[6])
	if _, err := os.Stat(target); err != nil {
		t.Fatal("dry run removed blob", err)
	}
	r.Action = "loomGC"
	if _, err := s.handle(t.Context(), r); err == nil {
		t.Fatal("missing confirmation")
	}
	r.ID = preview.Plan
	sess.Digest.Text = "loom://" + ids[6]
	if _, err := s.handle(t.Context(), r); err == nil {
		t.Fatal("stale preview")
	}
	sess.Digest.Text = ""
	s.agents = map[string]*agentSlot{"busy": {active: &operation{}}}
	if _, err := s.handle(t.Context(), r); err == nil {
		t.Fatal("GC during active turn")
	}
	delete(s.agents, "busy")
	if got := run(t, s, r).(task.LoomGCResult); got != preview {
		t.Fatal(got)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatal("blob not reclaimed", err)
	}
	for _, p := range []string{"", project} {
		got := run(t, s, request{Action: "loom", Agent: id, Project: p}).(data)
		if p == "" && got["Bytes"] != int64(700) || p != "" && got["Bytes"] != int64(600) {
			t.Fatal(got)
		}
	}
}

func TestLoomAutomaticGC(t *testing.T) {
	for _, write := range []bool{false, true} {
		s := fixture(t, nil)
		s.cfg = config.Default()
		c := &s.cfg.Storage.Blob
		c.LoomMaxStoreBytes = 1000
		c.LoomMaxArtifactBytes = 1000
		id := run(t, s, request{Action: "create", Text: "qa"}).(data)["Agent"].(string)
		project := t.TempDir()
		ids := seedLoom(t, s, id, project, 9)
		r := request{Action: "loom", Agent: id, Project: project}
		c.LoomGC.Disabled = true
		s.sweepLoom()
		if run(t, s, r).(data)["Bytes"] != int64(900) {
			t.Fatal("disabled GC ran")
		}
		c.LoomGC.Disabled = false
		want := int64(600)
		if write {
			root := filepath.Join(s.dir, "loom", id, q3.Scope(project))
			db, err := sqlite.Open(t.Context(), filepath.Join(root, "artifacts.sqlite"))
			if err != nil {
				t.Fatal(err)
			}
			blobs, err := localfs.Open(filepath.Join(root, "blobs"))
			if err != nil {
				t.Fatal(err)
			}
			store := task.NewLoomStoreWithOptions(db, blobs, s.state.Lookup(id).LoomOptions(*c, q3.Scope(project)))
			_, err = store.Put(t.Context(), strings.Repeat("a", 200), "text/plain", nil)
			_ = db.Close()
			_ = blobs.Close()
			if err != nil {
				t.Fatal(err)
			}
			want += 200
		} else {
			s.sweepLoom()
		}
		got := run(t, s, r).(data)
		if got["Bytes"] != want {
			t.Fatal(got)
		}
		raw, _ := json.Marshal(got["Entries"])
		for _, i := range []int{0, 1, 4} {
			if strings.Contains(string(raw), ids[i]) {
				t.Fatal("not oldest first", i)
			}
		}
	}
}

func TestLoomGCResumesCommittedUnlinks(t *testing.T) {
	s := fixture(t, nil)
	s.cfg = config.Default()
	id := run(t, s, request{Action: "create", Text: "qa"}).(data)["Agent"].(string)
	ids := seedLoom(t, s, id, "", 5)
	root := filepath.Join(s.dir, "loom", id, "general")
	db, err := sqlite.Open(t.Context(), filepath.Join(root, "artifacts.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	victim, err := db.Get(t.Context(), ids[4])
	if err != nil {
		t.Fatal(err)
	}
	// Simulate shutdown between the SQLite transaction and filesystem deletion.
	if _, err := db.RemoveLoom(t.Context(), []domain.Artifact{victim}); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	preview := run(t, s, request{Action: "loomGCPreview", Agent: id}).(task.LoomGCResult)
	if preview.Pending != 1 {
		t.Fatal(preview)
	}
	target := filepath.Join(root, "blobs", victim.BlobKey)
	if _, err := os.Stat(target); err != nil {
		t.Fatal(err)
	}
	s.sweepLoom()
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatal("pending blob survived", err)
	}
	if run(t, s, request{Action: "loom", Agent: id}).(data)["Bytes"] != int64(400) {
		t.Fatal("below threshold data removed")
	}
}
