package desktopdb_test

import (
	"bufio"
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/desktopdb"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/store"
)

// crashCopy copies a live write-ahead-log fixture into a fresh container with
// the main file, the log and the shared-memory file, as the app leaves them
// when it is killed. No connection holds the copy open.
func crashCopy(t *testing.T, live *source) *source {
	t.Helper()
	container := t.TempDir()
	if err := os.MkdirAll(filepath.Join(container, "Message"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"", "-wal", "-shm"} {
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
	return &source{t: t, Container: container, Path: filepath.Join(container, "ChatStorage.sqlite")}
}

type fileState struct {
	data  []byte
	mtime time.Time
	mode  os.FileMode
}

// containerState records bytes, modification time and mode of every entry.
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

func assertSameState(t *testing.T, before, after map[string]fileState) {
	t.Helper()
	if len(before) != len(after) {
		t.Fatalf("container entries changed: before %d after %d", len(before), len(after))
	}
	for p, b := range before {
		a, ok := after[p]
		if !ok {
			t.Fatalf("%s disappeared", p)
		}
		if !bytes.Equal(a.data, b.data) {
			t.Fatalf("%s bytes changed during the sync", p)
		}
		if !a.mtime.Equal(b.mtime) || a.mode != b.mode {
			t.Fatalf("%s time or mode changed during the sync", p)
		}
	}
}

// dataFiles lists every path under the data folder, relative to it.
func dataFiles(t *testing.T, e *env) []string {
	t.Helper()
	var out []string
	root := e.Dir.Path()
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p != root {
			rel, _ := filepath.Rel(root, p)
			out = append(out, rel)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(out)
	return out
}

// assertNoSourceCopy fails when a file in the data folder holds text of a chat
// that is not allowlisted, or when a file appeared that is not one of ours.
func assertNoSourceCopy(t *testing.T, e *env) {
	t.Helper()
	known := map[string]bool{"logs": true, "media": true, "allowlist.json": true, "sync.lock": true, "messages.db.running": true}
	for _, db := range []string{"messages.db", "media-queue.db"} {
		for _, s := range []string{"", "-wal", "-shm", "-journal"} {
			known[db+s] = true
		}
	}
	for _, rel := range dataFiles(t, e) {
		top := strings.SplitN(rel, string(filepath.Separator), 2)[0]
		if !known[top] {
			t.Errorf("unexpected entry in the data folder during a sync: %s", rel)
		}
		p := filepath.Join(e.Dir.Path(), rel)
		if info, err := os.Lstat(p); err == nil && info.Mode().IsRegular() {
			data, err := os.ReadFile(p) //nolint:gosec // test temp directory
			if err == nil && bytes.Contains(data, []byte(canary)) {
				t.Errorf("text of a hidden chat was written to %s", rel)
			}
		}
	}
}

// watchDataDir checks the data folder while each sync holds the source open.
func watchDataDir(t *testing.T, e *env) *int {
	t.Helper()
	calls := 0
	restore := desktopdb.SetAfterSourceOpen(func() {
		calls++
		assertNoSourceCopy(t, e)
	})
	t.Cleanup(restore)
	return &calls
}

// appProcess is the WhatsApp app stand-in: another process that holds the
// source open in write-ahead-log mode and writes on request.
type appProcess struct {
	t   *testing.T
	in  *bufio.Writer
	out *bufio.Reader
	cmd *exec.Cmd
}

const appEnv = "DESKTOPDB_TEST_APP_DB"

// TestHelperAppProcess is not a test: it is the body of appProcess when the
// test binary runs itself with appEnv set.
func TestHelperAppProcess(t *testing.T) {
	path := os.Getenv(appEnv)
	if path == "" {
		t.Skip("helper process only")
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		os.Exit(2)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`PRAGMA wal_autocheckpoint=0`); err != nil {
		os.Exit(2)
	}
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM ZWAMESSAGE`).Scan(&n); err != nil {
		os.Exit(2)
	}
	fmt.Println("ready")
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		var err error
		for i := 0; i < strings.Count(sc.Text(), "w"); i++ {
			_, err = db.Exec(`INSERT INTO ZWAMESSAGE(ZCHATSESSION, ZMESSAGEDATE, ZTEXT, ZISFROMME, ZFROMJID, ZMESSAGETYPE)
				VALUES (?, ?, ?, 0, '200000000009@s.whatsapp.net', 0)`, i%2+1, coreSeconds(now.Add(-time.Minute)), "written by the app")
			if err != nil {
				break
			}
		}
		fmt.Println("done", err == nil)
	}
	os.Exit(0) // keep the log: an app that exits never checkpoints here
}

func startApp(t *testing.T, path string) *appProcess {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperAppProcess$") //nolint:gosec // the test binary itself
	cmd.Env = append(os.Environ(), appEnv+"="+path)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	a := &appProcess{t: t, in: bufio.NewWriter(stdin), out: bufio.NewReader(stdout), cmd: cmd}
	t.Cleanup(func() {
		_ = stdin.Close()
		_ = cmd.Wait()
	})
	if line, _ := a.out.ReadString('\n'); line != "ready\n" {
		t.Fatalf("app process did not start: %q", line)
	}
	return a
}

// write asks the app to insert n messages, alternating allowed and hidden chat.
func (a *appProcess) write(n int) {
	a.t.Helper()
	_, _ = fmt.Fprintln(a.in, strings.Repeat("w", n))
	_ = a.in.Flush()
	if line, _ := a.out.ReadString('\n'); line != "done true\n" {
		a.t.Fatalf("app write failed: %q", line)
	}
}

func liveWalSource(t *testing.T) *source {
	t.Helper()
	src := twoChats(t, sourceOpts{wal: true})
	src.close() // the in-process fixture connection must not share the app's locks
	return src
}

func TestAppOpenInAnotherProcessIsReadWithoutTouchingContainer(t *testing.T) {
	src := liveWalSource(t)
	app := startApp(t, src.Path)
	app.write(2) // one allowed, one hidden, both only in the log
	e := newEnv(t, src)
	e.allow(allowedJID)
	calls := watchDataDir(t, e)

	for _, suffix := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(src.Path + suffix); err != nil {
			t.Fatalf("fixture has no %s: %v", suffix, err)
		}
	}
	before := containerState(t, src.Container)
	r := e.mustRun()
	assertSameState(t, before, containerState(t, src.Container))
	if r.Messages != 4 {
		t.Fatalf("copied %d rows, want 4 including the row only in the log", r.Messages)
	}
	if *calls != 1 {
		t.Fatalf("source-open hook ran %d times", *calls)
	}
}

func TestSyncWhileAppWritesInAnotherProcess(t *testing.T) {
	src := liveWalSource(t)
	app := startApp(t, src.Path)
	e := newEnv(t, src)
	e.allow(allowedJID)
	watchDataDir(t, e)

	stop := make(chan struct{})
	writes := make(chan int)
	// Every run re-reads the 7-day window, so the writer is paced and capped
	// to keep the test short even under the race detector.
	go func() {
		n := 0
		for n < 400 {
			select {
			case <-stop:
				writes <- n
				return
			case <-time.After(time.Millisecond):
				_, _ = fmt.Fprintln(app.in, "ww")
				_ = app.in.Flush()
				_, _ = app.out.ReadString('\n')
				n += 2
			}
		}
		<-stop
		writes <- n
	}()
	for i := 0; i < 10; i++ {
		r, err := e.run()
		if err != nil && !errors.Is(err, desktopdb.ErrSourceBusy) {
			t.Fatalf("run %d: state=%s err=%v", i, r.State, err)
		}
	}
	close(stop)
	n := <-writes
	if n == 0 {
		t.Fatal("the app wrote nothing while the syncs ran")
	}
	t.Logf("the app wrote %d rows during 10 syncs", n)
	before := containerState(t, src.Container)
	e.mustRun()
	assertSameState(t, before, containerState(t, src.Container))
	if got, want := e.count(`SELECT count(*) FROM messages WHERE chat_jid = ?`, allowedJID), 3+n/2; got != want {
		t.Fatalf("local rows = %d, want %d", got, want)
	}
	if got := e.count(`SELECT count(*) FROM messages WHERE chat_jid = ?`, hiddenJID); got != 0 {
		t.Fatalf("hidden rows copied: %d", got)
	}
}

func TestWalLeftByKilledAppIsReadWithoutTouchingContainer(t *testing.T) {
	live := twoChats(t, sourceOpts{wal: true})
	src := crashCopy(t, live)
	e := newEnv(t, src)
	e.allow(allowedJID)
	calls := watchDataDir(t, e)

	before := containerState(t, src.Container)
	r := e.mustRun()
	assertSameState(t, before, containerState(t, src.Container))
	if r.Messages != 3 {
		t.Fatalf("copied %d rows from the log, want 3", r.Messages)
	}
	if n := e.count(`SELECT count(*) FROM messages WHERE chat_jid = ?`, allowedJID); n != 3 {
		t.Fatalf("local rows = %d, want 3", n)
	}
	if *calls != 1 {
		t.Fatalf("source-open hook ran %d times", *calls)
	}
}

func TestWalWithoutSharedMemoryFileSkipsRunAndKeepsOldData(t *testing.T) {
	live := twoChats(t, sourceOpts{wal: true})
	src := crashCopy(t, live)
	e := newEnv(t, src)
	e.allow(allowedJID)
	e.mustRun()
	if err := os.Remove(src.Path + "-shm"); err != nil {
		t.Fatal(err)
	}
	before := containerState(t, src.Container)
	r, err := e.run()
	if !errors.Is(err, desktopdb.ErrSourceBusy) || r.State != desktopdb.StateSourceBusy {
		t.Fatalf("state=%q err=%v", r.State, err)
	}
	assertSameState(t, before, containerState(t, src.Container))
	if n := e.count(`SELECT count(*) FROM messages WHERE chat_jid = ?`, allowedJID); n != 3 {
		t.Fatalf("old rows = %d, want 3", n)
	}
	if got := e.meta("source_state"); got != desktopdb.StateSourceBusy {
		t.Fatalf("source_state = %q", got)
	}
}

func TestSourceWithoutLogIsReadWithoutTouchingContainer(t *testing.T) {
	src := twoChats(t, sourceOpts{wal: true})
	src.close() // last close folds the log into the main file and removes it
	if _, err := os.Stat(src.Path + "-wal"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("fixture still has a log: %v", err)
	}
	e := newEnv(t, src)
	e.allow(allowedJID)
	watchDataDir(t, e)
	before := containerState(t, src.Container)
	if r := e.mustRun(); r.Messages != 3 {
		t.Fatalf("copied %d rows, want 3", r.Messages)
	}
	assertSameState(t, before, containerState(t, src.Container))
}

func TestSourceChangedWhileReadWithoutLockIsRetriedLater(t *testing.T) {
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
	restore()
	if r := e.mustRun(); r.State != desktopdb.StateOK {
		t.Fatalf("next run state = %q", r.State)
	}
	if n := e.count(`SELECT count(*) FROM messages WHERE chat_jid = ?`, allowedJID); n != 4 {
		t.Fatalf("local rows = %d, want 4", n)
	}
}

func TestLeftoverSnapshotFoldersRemovedWithoutFollowingLinks(t *testing.T) {
	src := twoChats(t, sourceOpts{})
	src.close()
	e := newEnv(t, src)
	e.allow(allowedJID)

	victim := t.TempDir()
	keep := filepath.Join(victim, "ChatStorage.sqlite")
	if err := os.WriteFile(keep, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := e.Dir.Join("snapshot-123")
	if err := os.MkdirAll(old, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(old, "ChatStorage.sqlite"), []byte(canary), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victim, filepath.Join(old, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victim, e.Dir.Join("snapshot-link")); err != nil {
		t.Fatal(err)
	}
	// Cleanup must not wait for a readable source.
	if err := os.Rename(src.Path, src.Path+".moved"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.run(); !errors.Is(err, desktopdb.ErrSourceNotFound) {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Lstat(old); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("leftover snapshot folder still there: %v", err)
	}
	if _, err := os.Lstat(e.Dir.Join("snapshot-link")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("leftover snapshot link still there: %v", err)
	}
	if data, err := os.ReadFile(keep); err != nil || string(data) != "keep" { //nolint:gosec // test temp directory
		t.Fatalf("a file behind a link was touched: %q %v", data, err)
	}
}

func TestSecondSyncWhileFirstRunsStopsWithoutReading(t *testing.T) {
	src := twoChats(t, sourceOpts{})
	src.close()
	e := newEnv(t, src)
	e.allow(allowedJID)
	var inner desktopdb.Result
	var innerErr error
	restore := desktopdb.SetAfterSourceOpen(func() {
		inner, innerErr = e.run()
	})
	defer restore()
	if r := e.mustRun(); r.Messages != 3 {
		t.Fatalf("first run copied %d", r.Messages)
	}
	if !errors.Is(innerErr, desktopdb.ErrSyncRunning) || inner.State != desktopdb.StateSyncRunning {
		t.Fatalf("second run: state=%q err=%v", inner.State, innerErr)
	}
	restore()
	if r := e.mustRun(); r.State != desktopdb.StateOK {
		t.Fatalf("run after the lock was released: %q", r.State)
	}
}

func TestUnreadableSourceKeepsOldData(t *testing.T) {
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

func TestRunReadsOneSnapshotTakenAtOpen(t *testing.T) {
	src := liveWalSource(t)
	app := startApp(t, src.Path)
	app.write(1) // makes sure the log and shared-memory files exist
	e := newEnv(t, src)
	e.allow(allowedJID)
	restore := desktopdb.SetAfterSourceOpen(func() { app.write(2) })
	r := e.mustRun()
	restore()
	if r.Messages != 4 {
		t.Fatalf("copied %d rows, want the 4 that existed at open", r.Messages)
	}
	e.mustRun()
	if n := e.count(`SELECT count(*) FROM messages WHERE chat_jid = ?`, allowedJID); n != 5 {
		t.Fatalf("local rows after the next run = %d, want 5", n)
	}
}
