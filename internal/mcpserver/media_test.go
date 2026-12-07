package mcpserver_test

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/store"
	_ "modernc.org/sqlite"
)

func markDone(t *testing.T, queuePath string, id int64, rel string) {
	t.Helper()
	db, err := sql.Open("sqlite", queuePath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.Exec(`UPDATE requests SET status='done', file_rel=? WHERE message_id=?`, rel, id); err != nil {
		t.Fatal(err)
	}
}

func TestMediaRequestRefusedForHiddenChat(t *testing.T) {
	e := newEnv(t)
	hidden := e.call("get_media", map[string]any{"message_id": e.f.HiddenMedia})
	missing := e.call("get_media", map[string]any{"message_id": 987654})
	if !hidden.IsError || text(t, hidden) != msgNotAvail || text(t, missing) != msgNotAvail {
		t.Fatalf("hidden = %q, missing = %q", text(t, hidden), text(t, missing))
	}
	if res := e.call("get_media", map[string]any{"message_id": 0}); !res.IsError {
		t.Error("message_id 0 accepted")
	}
	q, err := store.OpenQueue(e.f.Dir.MediaQueueDB(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = q.Close() }()
	if _, ok, _ := q.Status(e.f.HiddenMedia); ok {
		t.Fatal("a hidden message reached the queue")
	}
}

func TestGetMediaNotMediaMessage(t *testing.T) {
	e := newEnv(t)
	id, err := messageID(t, e, "allowed-0")
	if err != nil {
		t.Fatal(err)
	}
	if out := decode[mediaOut](t, e.call("get_media", map[string]any{"message_id": id})); out.Status != "not_media" || out.Path != "" {
		t.Fatalf("out = %+v", out)
	}
}

func TestGetMediaQueuesThenReady(t *testing.T) {
	e := newEnv(t)
	args := map[string]any{"message_id": e.f.AllowedMedia}
	out := decode[mediaOut](t, e.call("get_media", args))
	if out.Status != "queued" || out.Path != "" || out.UntrustedFileName != "photo-1.jpg" || out.Mime != "image/jpeg" {
		t.Fatalf("first call = %+v", out)
	}
	if res := e.call("get_media", args); !contains(text(t, res), "about 10 seconds") {
		t.Fatalf("queued text lacks the retry hint: %s", text(t, res))
	}

	mediaDir := e.f.Dir.Join("media")
	if err := os.MkdirAll(mediaDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mediaDir, "one.jpg"), []byte("12345"), 0o600); err != nil {
		t.Fatal(err)
	}
	markDone(t, e.f.Dir.MediaQueueDB(), e.f.AllowedMedia, "one.jpg")
	out = decode[mediaOut](t, e.call("get_media", args))
	want, err := filepath.EvalSymlinks(filepath.Join(mediaDir, "one.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	if out.Status != "ready" || out.Path != want || out.SizeBytes != 5 {
		t.Fatalf("ready call = %+v", out)
	}
}

func TestMediaPathStaysInsideMediaDir(t *testing.T) {
	e := newEnv(t)
	args := map[string]any{"message_id": e.f.AllowedMedia}
	decode[mediaOut](t, e.call("get_media", args))
	mediaDir := e.f.Dir.Join("media")
	if err := os.MkdirAll(mediaDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(e.f.Dir.MessagesDB(), filepath.Join(mediaDir, "link.jpg")); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"../messages.db", "/etc/hosts", "link.jpg", "missing.jpg", "", "sub/../../messages.db"} {
		markDone(t, e.f.Dir.MediaQueueDB(), e.f.AllowedMedia, rel)
		out := decode[mediaOut](t, e.call("get_media", args))
		if out.Status == "ready" || out.Path != "" {
			t.Errorf("file_rel %q gave %+v", rel, out)
		}
	}
}

func TestGetMediaFailedRequestIsQueuedAgain(t *testing.T) {
	e := newEnv(t)
	args := map[string]any{"message_id": e.f.AllowedMedia}
	decode[mediaOut](t, e.call("get_media", args))
	db, err := sql.Open("sqlite", e.f.Dir.MediaQueueDB())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.Exec(`UPDATE requests SET status='failed'`); err != nil {
		t.Fatal(err)
	}
	if out := decode[mediaOut](t, e.call("get_media", args)); out.Status != "queued" {
		t.Fatalf("status = %q", out.Status)
	}
	if _, err := db.Exec(`UPDATE requests SET status='unavailable'`); err != nil {
		t.Fatal(err)
	}
	if out := decode[mediaOut](t, e.call("get_media", args)); out.Status != "unavailable" {
		t.Fatalf("status = %q", out.Status)
	}
}

func TestGetMediaQueueFull(t *testing.T) {
	e := newEnv(t)
	q, err := store.OpenQueue(e.f.Dir.MediaQueueDB(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = q.Close() }()
	for i := int64(1000); i < 1000+store.MaxPendingMedia; i++ {
		if err := q.Enqueue(i); err != nil {
			t.Fatal(err)
		}
	}
	res := e.call("get_media", map[string]any{"message_id": e.f.AllowedMedia})
	if !res.IsError || text(t, res) != queueFullText {
		t.Fatalf("result = %q", text(t, res))
	}
}
