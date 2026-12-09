package desktopdb_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/desktopdb"
)

// A run that ends source_busy on the lock-free path must leave messages.db as
// it was: no new rows, no moved watermark, no revoked rows.
func TestSourceChangedWhileReadWithoutLockSavesNothing(t *testing.T) {
	src := twoChats(t, sourceOpts{})
	e := newEnv(t, src)
	e.allow(allowedJID)

	restore := desktopdb.SetAfterSourceOpen(func() {
		src.message(1, now.Add(-time.Minute), "written while the sync reads")
	})
	defer restore()
	r, err := e.run()
	if !errors.Is(err, desktopdb.ErrSourceBusy) || r.State != desktopdb.StateSourceBusy {
		t.Fatalf("state=%q err=%v", r.State, err)
	}
	if n := e.count(`SELECT count(*) FROM messages`); n != 0 {
		t.Fatalf("rows saved by a busy first run = %d, want 0", n)
	}
	if n := e.count(`SELECT count(*) FROM meta WHERE key LIKE 'wm:%'`); n != 0 {
		t.Fatalf("watermarks saved by a busy first run = %d, want 0", n)
	}
	if n := e.count(`SELECT count(*) FROM chats`); n != 0 {
		t.Fatalf("catalog rows saved by a busy first run = %d, want 0", n)
	}
	if got := e.meta("source_state"); got != desktopdb.StateSourceBusy {
		t.Fatalf("source_state = %q", got)
	}
}

func TestBusyRunAfterGoodRunKeepsWatermarkAndRowsUnchanged(t *testing.T) {
	src := twoChats(t, sourceOpts{})
	e := newEnv(t, src)
	e.allow(allowedJID)
	e.mustRun()
	wm := e.meta("wm:" + allowedJID)
	if wm == "" {
		t.Fatal("no watermark after a good run")
	}

	restore := desktopdb.SetAfterSourceOpen(func() {
		src.message(1, now.Add(-time.Minute), "written while the sync reads")
	})
	defer restore()
	if _, err := e.run(); !errors.Is(err, desktopdb.ErrSourceBusy) {
		t.Fatalf("err = %v", err)
	}
	if got := e.meta("wm:" + allowedJID); got != wm {
		t.Fatalf("watermark moved from %s to %s", wm, got)
	}
	if n := e.count(`SELECT count(*) FROM messages WHERE chat_jid = ?`, allowedJID); n != 3 {
		t.Fatalf("rows = %d, want 3", n)
	}
	if n := e.count(`SELECT count(*) FROM messages WHERE revoked = 1`); n != 0 {
		t.Fatalf("revoked rows = %d, want 0", n)
	}
	restore()
	e.mustRun()
	if n := e.count(`SELECT count(*) FROM messages WHERE chat_jid = ?`, allowedJID); n != 4 {
		t.Fatalf("rows after the retry = %d, want 4", n)
	}
}

// A locked read is consistent by itself, so a run that writes in a log-mode
// source still commits normally.
func TestGoodRunOnLockFreePathStillCommits(t *testing.T) {
	src := twoChats(t, sourceOpts{})
	e := newEnv(t, src)
	e.allow(allowedJID)
	r := e.mustRun()
	if r.Messages != 3 || e.count(`SELECT count(*) FROM messages`) != 3 || e.count(`SELECT count(*) FROM chats`) != 1 {
		t.Fatalf("result = %+v", r)
	}
}

// An open that fails because the app is starting or stopping is a state to
// retry, not a broken source.
func TestTransientOpenFailureReportsSourceBusy(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("file modes do not stop root")
	}
	live := twoChats(t, sourceOpts{wal: true})
	src := crashCopy(t, live)
	e := newEnv(t, src)
	e.allow(allowedJID)
	shm := src.Path + "-shm"
	if err := os.Chmod(shm, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(shm, 0o600) })
	r, err := e.run()
	if !errors.Is(err, desktopdb.ErrSourceBusy) || r.State != desktopdb.StateSourceBusy {
		t.Fatalf("state=%q err=%v", r.State, err)
	}
}

func TestSourceConnectionKeepsTemporaryDataInMemory(t *testing.T) {
	src := twoChats(t, sourceOpts{})
	got, err := desktopdb.SourceTempStore(src.Path)
	if err != nil {
		t.Fatal(err)
	}
	if got != 2 {
		t.Fatalf("temp_store = %d, want 2 (memory)", got)
	}
}

func TestSymlinkedDataFolderRefusesTheRun(t *testing.T) {
	src := twoChats(t, sourceOpts{})
	e := newEnv(t, src)
	e.allow(allowedJID)
	real := e.Dir.Path()
	moved := real + ".real"
	if err := os.Rename(real, moved); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(moved, real); err != nil {
		t.Fatal(err)
	}
	if _, err := e.run(); !errors.Is(err, desktopdb.ErrStore) {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(moved, "messages.db")); err == nil {
		t.Fatal("a run wrote through a symlinked data folder")
	}
}
