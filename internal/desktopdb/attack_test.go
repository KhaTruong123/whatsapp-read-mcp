package desktopdb_test

import (
	"bytes"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/desktopdb"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/store"
)

// victimFile is a synthetic stand-in for a protected file elsewhere on the
// disk. check fails the test when its bytes, mode or neighbours changed.
type victimFile struct {
	path string
	data []byte
	mode os.FileMode
}

func newVictimFile(t *testing.T) *victimFile {
	t.Helper()
	v := &victimFile{path: filepath.Join(t.TempDir(), "protected.bin"), data: []byte("synthetic protected bytes"), mode: 0o644}
	if err := os.WriteFile(v.path, v.data, v.mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(v.path, v.mode); err != nil {
		t.Fatal(err)
	}
	return v
}

func (v *victimFile) check(t *testing.T) {
	t.Helper()
	got, err := os.ReadFile(v.path)
	if err != nil || !bytes.Equal(got, v.data) {
		t.Fatalf("the linked file changed: %q %v", got, err)
	}
	info, err := os.Stat(v.path)
	if err != nil || info.Mode().Perm() != v.mode {
		t.Fatalf("the linked file mode changed: %v %v", info, err)
	}
}

// victimDir is a synthetic folder outside the data folder.
type victimDir struct {
	path string
	mode os.FileMode
}

func newVictimDir(t *testing.T) *victimDir {
	t.Helper()
	v := &victimDir{path: filepath.Join(t.TempDir(), "protected-dir"), mode: 0o755}
	if err := os.Mkdir(v.path, v.mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(v.path, v.mode); err != nil {
		t.Fatal(err)
	}
	return v
}

func (v *victimDir) names(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(v.path)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	sort.Strings(out)
	return out
}

func (v *victimDir) check(t *testing.T, before []string) {
	t.Helper()
	info, err := os.Stat(v.path)
	if err != nil || info.Mode().Perm() != v.mode {
		t.Fatalf("the linked folder mode changed: %v %v", info, err)
	}
	after := v.names(t)
	if len(after) != len(before) {
		t.Fatalf("the linked folder gained or lost entries: before %v after %v", before, after)
	}
}

func attackEnv(t *testing.T) *env {
	t.Helper()
	src := twoChats(t, sourceOpts{})
	src.close()
	e := newEnv(t, src)
	e.allow(allowedJID)
	return e
}

func requireStoreError(t *testing.T, e *env) {
	t.Helper()
	res, err := e.run()
	if !errors.Is(err, desktopdb.ErrStore) || res.State != desktopdb.StateStoreError {
		t.Fatalf("run = state %q err %v, want a store error", res.State, err)
	}
}

func TestSymlinkInPlaceOfSQLiteFileIsRefusedAndTargetUntouched(t *testing.T) {
	for _, name := range []string{
		"messages.db", "messages.db-journal", "messages.db-wal", "messages.db-shm",
		"media-queue.db", "media-queue.db-journal", "media-queue.db-wal", "media-queue.db-shm",
	} {
		t.Run(name, func(t *testing.T) {
			e := attackEnv(t)
			v := newVictimFile(t)
			if err := os.Symlink(v.path, e.Dir.Join(name)); err != nil {
				t.Fatal(err)
			}
			requireStoreError(t, e)
			v.check(t)
		})
	}
}

func TestHardLinkInPlaceOfSQLiteFileIsRefusedAndTargetUntouched(t *testing.T) {
	for _, name := range []string{"messages.db", "messages.db-journal", "media-queue.db", "media-queue.db-journal"} {
		t.Run(name, func(t *testing.T) {
			e := attackEnv(t)
			v := newVictimFile(t)
			if err := os.Link(v.path, e.Dir.Join(name)); err != nil {
				t.Fatal(err)
			}
			requireStoreError(t, e)
			v.check(t)
		})
	}
}

func TestSymlinkedQueueIsNotCopiedIntoDataFolder(t *testing.T) {
	e := attackEnv(t)
	v := newVictimFile(t)
	if err := os.Symlink(v.path, e.Dir.MediaQueueDB()); err != nil {
		t.Fatal(err)
	}
	requireStoreError(t, e)
	entries, err := os.ReadDir(e.Dir.Path())
	if err != nil {
		t.Fatal(err)
	}
	for _, en := range entries {
		if en.Name() == "media-queue.db.pre-identity.bak" {
			t.Fatal("the data folder holds a copy of the link target")
		}
	}
	v.check(t)
}

func TestSymlinkedLogsFolderIsRefusedAndTargetUntouched(t *testing.T) {
	e := attackEnv(t)
	v := newVictimDir(t)
	before := v.names(t)
	if err := os.RemoveAll(e.Dir.Join("logs")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(v.path, e.Dir.Join("logs")); err != nil {
		t.Fatal(err)
	}
	requireStoreError(t, e)
	v.check(t, before)
}

func TestSymlinkedLockFileIsRefusedAndTargetUntouched(t *testing.T) {
	e := attackEnv(t)
	v := newVictimFile(t)
	if err := os.Symlink(v.path, e.Dir.Join("sync.lock")); err != nil {
		t.Fatal(err)
	}
	requireStoreError(t, e)
	v.check(t)
}

func TestHardLinkedLockFileIsRefusedAndTargetUntouched(t *testing.T) {
	e := attackEnv(t)
	v := newVictimFile(t)
	if err := os.Link(v.path, e.Dir.Join("sync.lock")); err != nil {
		t.Fatal(err)
	}
	requireStoreError(t, e)
	v.check(t)
}

func TestSymlinkedMediaFolderReceivesNoCopy(t *testing.T) {
	src, sid := mediaSource(t, "holiday.jpg", "chats/a/holiday.jpg")
	src.file("chats/a/holiday.jpg", []byte("synthetic-bytes"))
	src.close()
	e := newEnv(t, src)
	e.allow(allowedJID)
	e.mustRun()
	v := newVictimDir(t)
	before := v.names(t)
	if err := os.Symlink(v.path, e.Dir.Join("media")); err != nil {
		t.Fatal(err)
	}
	request(t, e, allowedJID, sid)
	v.check(t, before)
}

func TestMediaFolderSwappedForLinkMidCopyReceivesNoWrite(t *testing.T) {
	src, sid := mediaSource(t, "holiday.jpg", "chats/a/holiday.jpg")
	src.file("chats/a/holiday.jpg", []byte("synthetic-bytes"))
	src.close()
	e := newEnv(t, src)
	e.allow(allowedJID)
	e.mustRun()
	v := newVictimDir(t)
	before := v.names(t)
	swapped := false
	restore := desktopdb.SetAfterMediaDirOpen(func() {
		if swapped {
			return
		}
		swapped = true
		media := e.Dir.Join("media")
		if err := os.Rename(media, media+".moved"); err != nil {
			t.Error(err)
			return
		}
		if err := os.Symlink(v.path, media); err != nil {
			t.Error(err)
		}
	})
	defer restore()
	id := e.messageID(allowedJID, sid)
	if err := e.queue().Enqueue(id, allowedJID, sid); err != nil {
		t.Fatal(err)
	}
	e.mustRun()
	if !swapped {
		t.Fatal("the swap hook never ran")
	}
	v.check(t, before)
	moved, err := os.ReadDir(e.Dir.Join("media.moved"))
	if err != nil || len(moved) != 1 {
		t.Fatalf("the copy did not stay in the folder that was opened: %v %v", moved, err)
	}
}

// newVictimWALDatabase makes a synthetic WAL-mode database in a folder of its
// own and returns its path and a check that fails when the database bytes or
// the folder entries changed.
func newVictimWALDatabase(t *testing.T) (string, func()) {
	t.Helper()
	dir := newVictimDir(t)
	path := filepath.Join(dir.path, "ChatStorage.sqlite")
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE ZWACHATSESSION(Z_PK INTEGER PRIMARY KEY, ZPARTNERNAME TEXT)`); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	data, err := os.ReadFile(path) //nolint:gosec // path is inside the test temp directory
	if err != nil {
		t.Fatal(err)
	}
	before := dir.names(t)
	return path, func() {
		t.Helper()
		got, err := os.ReadFile(path) //nolint:gosec // path is inside the test temp directory
		if err != nil || !bytes.Equal(got, data) {
			t.Fatalf("the linked database changed: %v", err)
		}
		if after := dir.names(t); strings.Join(after, ",") != strings.Join(before, ",") {
			t.Fatalf("files appeared next to the linked database: before %v after %v", before, after)
		}
	}
}

func TestMessagesDBSwappedForLinkDuringSyncLeavesTargetUntouchedAndMediaStillCopies(t *testing.T) {
	src, sid := mediaSource(t, "holiday.jpg", "chats/a/holiday.jpg")
	src.file("chats/a/holiday.jpg", []byte("synthetic-bytes"))
	src.close()
	e := newEnv(t, src)
	e.allow(allowedJID)
	e.mustRun()
	id := e.messageID(allowedJID, sid)
	if err := e.queue().Enqueue(id, allowedJID, sid); err != nil {
		t.Fatal(err)
	}
	target, check := newVictimWALDatabase(t)
	restore := desktopdb.SetAfterSourceOpen(func() {
		if err := os.Rename(e.Dir.MessagesDB(), e.Dir.Join("moved.db")); err != nil {
			t.Error(err)
		}
		if err := os.Symlink(target, e.Dir.MessagesDB()); err != nil {
			t.Error(err)
		}
	})
	_, _ = e.run()
	restore()
	check()
	req, ok, err := e.queue().Result(id)
	if err != nil || !ok || req.Status != store.StatusDone {
		t.Fatalf("request after the swap = %+v %v %v", req, ok, err)
	}
}

func TestNamedPipeInPlaceOfAllowlistEndsRunAndReleasesLock(t *testing.T) {
	e := attackEnv(t)
	if err := os.Remove(e.Dir.AllowlistFile()); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(e.Dir.AllowlistFile(), 0o600); err != nil {
		t.Fatal(err)
	}
	type outcome struct {
		res desktopdb.Result
		err error
	}
	done := make(chan outcome, 1)
	go func() { r, err := e.run(); done <- outcome{r, err} }()
	select {
	case o := <-done:
		if !errors.Is(o.err, desktopdb.ErrAllowlistBad) {
			t.Fatalf("run = %q %v, want an allowlist error", o.res.State, o.err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the run hung on a named pipe in place of the allowlist")
	}
	// The lock is free again: the next run is not "already running".
	if err := os.Remove(e.Dir.AllowlistFile()); err != nil {
		t.Fatal(err)
	}
	e.allow(allowedJID)
	if _, err := e.run(); errors.Is(err, desktopdb.ErrSyncRunning) {
		t.Fatal("the lock was still held after the run ended")
	}
}

func TestRunMarkerLeftByKilledRunIsClearedAndNextSyncRefillsStore(t *testing.T) {
	e := attackEnv(t)
	if _, err := e.run(); err != nil {
		t.Fatal(err)
	}
	marker := e.Dir.Join("messages.db.running")
	if _, err := os.Lstat(marker); !os.IsNotExist(err) {
		t.Fatalf("a finished run left its marker: %v", err)
	}
	countRows := func() int {
		db, err := sql.Open("sqlite", "file:"+e.Dir.MessagesDB()+"?mode=ro")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = db.Close() }()
		var n int
		if err := db.QueryRow(`SELECT count(*) FROM messages`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	want := countRows()
	if want == 0 {
		t.Fatal("the first sync stored no messages")
	}
	if err := os.WriteFile(marker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := e.run(); err != nil {
		t.Fatal(err)
	}
	if got := countRows(); got != want {
		t.Fatalf("the sync after a killed run stored %d messages, want %d", got, want)
	}
	if _, err := os.Lstat(marker); !os.IsNotExist(err) {
		t.Fatalf("the recovery run left its marker: %v", err)
	}
}
