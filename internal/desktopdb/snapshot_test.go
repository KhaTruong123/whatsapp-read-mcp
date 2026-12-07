package desktopdb_test

import (
	"bytes"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/desktopdb"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/store"
)

// walCopy copies a live write-ahead-log fixture into a fresh container with
// the main file and the log only, as the app leaves them when it exits
// without a checkpoint. The returned source has no open connection.
func walCopy(t *testing.T, live *source) *source {
	t.Helper()
	container := t.TempDir()
	if err := os.MkdirAll(filepath.Join(container, "Message"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"", "-wal"} {
		data, err := os.ReadFile(live.Path + suffix) //nolint:gosec // synthetic fixture path
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(container, "ChatStorage.sqlite"+suffix), data, 0o600); err != nil { //nolint:gosec // synthetic fixture path
			t.Fatal(err)
		}
	}
	if info, err := os.Stat(filepath.Join(container, "ChatStorage.sqlite-wal")); err != nil || info.Size() == 0 {
		t.Fatalf("fixture log is empty: %v", err)
	}
	db, err := sql.Open("sqlite", filepath.Join(container, "ChatStorage.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	return &source{t: t, Container: container, Path: filepath.Join(container, "ChatStorage.sqlite")}
}

type fileState struct {
	data  []byte
	mtime time.Time
	mode  os.FileMode
}

func containerState(t *testing.T, dir string) map[string]fileState {
	t.Helper()
	out := map[string]fileState{}
	err := filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		st := fileState{mtime: info.ModTime(), mode: info.Mode()}
		if info.Mode().IsRegular() {
			if st.data, err = os.ReadFile(p); err != nil { //nolint:gosec // synthetic fixture path
				return err
			}
		}
		out[p] = st
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func snapshotDirs(t *testing.T, e *env) []string {
	t.Helper()
	var out []string
	for _, n := range dirListing(t, e.Dir.Path()) {
		if strings.HasPrefix(n, "snapshot-") {
			out = append(out, n)
		}
	}
	return out
}

func TestWalSourceLeavesContainerUntouchedAndReadsLogRows(t *testing.T) {
	live := twoChats(t, sourceOpts{wal: true})
	src := walCopy(t, live)
	e := newEnv(t, src)
	e.allow(allowedJID)

	before := containerState(t, src.Container)
	r := e.mustRun()
	after := containerState(t, src.Container)

	if len(before) != len(after) {
		t.Fatalf("container entries changed: before %d after %d", len(before), len(after))
	}
	for p, b := range before {
		a, ok := after[p]
		if !ok {
			t.Fatalf("%s disappeared", p)
		}
		if !bytes.Equal(a.data, b.data) || !a.mtime.Equal(b.mtime) || a.mode != b.mode {
			t.Fatalf("%s changed during the sync", p)
		}
	}
	if r.Messages != 3 {
		t.Fatalf("copied %d rows from the log, want 3", r.Messages)
	}
	if n := e.count(`SELECT count(*) FROM messages WHERE chat_jid = ?`, allowedJID); n != 3 {
		t.Fatalf("local rows = %d, want 3", n)
	}
	if left := snapshotDirs(t, e); len(left) != 0 {
		t.Fatalf("snapshot copy left behind: %v", left)
	}
}

func TestWalSourceWithAppStillOpenLeavesFilesUntouched(t *testing.T) {
	src := twoChats(t, sourceOpts{wal: true})
	e := newEnv(t, src)
	e.allow(allowedJID)
	before := map[string][]byte{}
	for _, suffix := range []string{"", "-wal"} {
		b, err := os.ReadFile(src.Path + suffix) //nolint:gosec // synthetic fixture path
		if err != nil {
			t.Fatal(err)
		}
		before[suffix] = b
	}
	if r := e.mustRun(); r.Messages != 3 {
		t.Fatalf("copied %d rows, want 3", r.Messages)
	}
	for suffix, b := range before {
		after, err := os.ReadFile(src.Path + suffix) //nolint:gosec // synthetic fixture path
		if err != nil || !bytes.Equal(after, b) {
			t.Fatalf("source%s changed during the sync", suffix)
		}
	}
	if left := snapshotDirs(t, e); len(left) != 0 {
		t.Fatalf("snapshot copy left behind: %v", left)
	}
}

func TestUnreadableSourceKeepsOldDataAndRemovesSnapshot(t *testing.T) {
	src := twoChats(t, sourceOpts{})
	src.close()
	e := newEnv(t, src)
	e.allow(allowedJID)
	e.mustRun()
	if err := os.WriteFile(src.Path, bytes.Repeat([]byte("not a database "), 400), 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := e.run()
	if !errors.Is(err, desktopdb.ErrSourceUnreadable) || r.State != desktopdb.StateSourceUnreadable {
		t.Fatalf("state=%q err=%v", r.State, err)
	}
	if n := e.count(`SELECT count(*) FROM messages WHERE chat_jid = ?`, allowedJID); n != 3 {
		t.Fatalf("old rows = %d, want 3", n)
	}
	if left := snapshotDirs(t, e); len(left) != 0 {
		t.Fatalf("snapshot copy left behind: %v", left)
	}
}

func TestCorruptAllowlistStopsWithoutDeleting(t *testing.T) {
	src, sid := mediaSource(t, "a.jpg", "chats/a/a.jpg")
	src.file("chats/a/a.jpg", []byte("data"))
	src.close()
	e := newEnv(t, src)
	e.allow(allowedJID)
	e.mustRun()
	req := request(t, e, allowedJID, sid)
	if req.Status != store.StatusDone || len(e.mediaFiles()) != 1 {
		t.Fatalf("setup: %+v %v", req, e.mediaFiles())
	}
	id := e.messageID(allowedJID, sid)
	rows := e.count(`SELECT count(*) FROM messages`)

	if err := os.WriteFile(e.Dir.AllowlistFile(), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := e.run()
	if !errors.Is(err, desktopdb.ErrAllowlistBad) || r.State != desktopdb.StateAllowlistBad {
		t.Fatalf("state=%q err=%v", r.State, err)
	}
	if r.Deleted != 0 {
		t.Fatalf("deleted = %d, want 0", r.Deleted)
	}
	if got := e.count(`SELECT count(*) FROM messages`); got != rows {
		t.Fatalf("rows = %d, want %d", got, rows)
	}
	if len(e.mediaFiles()) != 1 {
		t.Fatalf("media files = %v", e.mediaFiles())
	}
	if _, ok, _ := e.queue().Status(id); !ok {
		t.Fatal("queue row was deleted")
	}
	if got := e.meta("source_state"); got != "allowlist_unreadable" {
		t.Fatalf("source_state = %q", got)
	}
}
