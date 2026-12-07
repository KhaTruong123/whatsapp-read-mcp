package desktopdb_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/desktopdb"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/store"
)

// mediaSource seeds an allowed chat with one media message and returns its
// source id.
func mediaSource(t *testing.T, title, localPath string) (*source, string) {
	t.Helper()
	src := newSource(t, sourceOpts{})
	src.chat(1, allowedJID, allowedName)
	src.chat(2, hiddenJID, hiddenName)
	pk := src.message(1, now.Add(-time.Hour), "")
	src.media(pk, title, localPath)
	return src, "1"
}

// request enqueues a download for a synced message and runs the sync again.
func request(t *testing.T, e *env, chat, srcID string) store.Request {
	t.Helper()
	id := e.messageID(chat, srcID)
	if err := e.queue().Enqueue(id, chat, srcID); err != nil {
		t.Fatal(err)
	}
	e.mustRun()
	req, ok, err := e.queue().Result(id)
	if err != nil || !ok {
		t.Fatalf("result: %v %v", ok, err)
	}
	return req
}

func TestMediaCopiedIntoMediaFolder(t *testing.T) {
	src, sid := mediaSource(t, "holiday.jpg", "chats/a/holiday.jpg")
	src.file("chats/a/holiday.jpg", []byte("synthetic-bytes"))
	src.close()
	e := newEnv(t, src)
	e.allow(allowedJID)
	e.mustRun()
	req := request(t, e, allowedJID, sid)
	if req.Status != store.StatusDone || req.FileRel == "" {
		t.Fatalf("request = %+v", req)
	}
	p := filepath.Join(e.Dir.Join("media"), req.FileRel)
	data, err := os.ReadFile(p) //nolint:gosec // path is inside the test temp directory
	if err != nil || string(data) != "synthetic-bytes" {
		t.Fatalf("copied file: %q %v", data, err)
	}
	info, _ := os.Stat(p)
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v", info.Mode().Perm())
	}
	dirInfo, _ := os.Stat(e.Dir.Join("media"))
	if dirInfo.Mode().Perm() != 0o700 {
		t.Fatalf("media dir mode = %v", dirInfo.Mode().Perm())
	}
}

func TestMediaNotOnDiskIsUnavailable(t *testing.T) {
	src, sid := mediaSource(t, "gone.jpg", "chats/a/gone.jpg")
	src.close()
	e := newEnv(t, src)
	e.allow(allowedJID)
	e.mustRun()
	req := request(t, e, allowedJID, sid)
	if req.Status != store.StatusUnavailable || len(e.mediaFiles()) != 0 {
		t.Fatalf("request = %+v files = %v", req, e.mediaFiles())
	}
}

func TestMediaWorkerRejectsMessageOutsideAllowlist(t *testing.T) {
	src := newSource(t, sourceOpts{})
	src.chat(1, allowedJID, allowedName)
	src.chat(2, hiddenJID, hiddenName)
	pk := src.message(2, now.Add(-time.Hour), "")
	src.media(pk, "secret.jpg", "chats/h/secret.jpg")
	src.file("chats/h/secret.jpg", []byte(canary))
	src.close()
	e := newEnv(t, src)
	e.allow(allowedJID, hiddenJID)
	e.mustRun()
	id := e.messageID(hiddenJID, "1")
	q := e.queue()
	if err := q.Enqueue(id, hiddenJID, "1"); err != nil {
		t.Fatal(err)
	}
	// The chat leaves the allowlist before the worker runs.
	e.allow(allowedJID)
	e.mustRun()
	if files := e.mediaFiles(); len(files) != 0 {
		t.Fatalf("a file of a chat that is not allowed was copied: %v", files)
	}
	if _, ok, _ := q.Status(id); ok {
		t.Fatal("queue row of a removed chat survived")
	}
}

func TestMediaCopyStaysInsideGroupContainer(t *testing.T) {
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "outside.txt"), []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"parent-dir":     "../ChatStorage.sqlite",
		"deep-parent":    "a/../../../outside.txt",
		"absolute":       filepath.Join(outside, "outside.txt"),
		"empty":          "",
		"nul-byte":       "a\x00b.jpg",
		"symlink-to-out": "link/outside.txt",
	}
	for name, ref := range cases {
		t.Run(name, func(t *testing.T) {
			src, sid := mediaSource(t, "x.jpg", ref)
			if err := os.Symlink(outside, filepath.Join(src.Container, "Message", "link")); err != nil {
				t.Fatal(err)
			}
			src.close()
			e := newEnv(t, src)
			e.allow(allowedJID)
			e.mustRun()
			req := request(t, e, allowedJID, sid)
			if req.Status == store.StatusDone || len(e.mediaFiles()) != 0 {
				t.Fatalf("request = %+v files = %v", req, e.mediaFiles())
			}
		})
	}
}

func TestMediaFileSymlinkOutsideIsRefusedEvenWhenFinalComponent(t *testing.T) {
	outside := t.TempDir()
	target := filepath.Join(outside, "t.txt")
	_ = os.WriteFile(target, []byte("outside"), 0o600)
	src, sid := mediaSource(t, "x.jpg", "file-link.jpg")
	if err := os.Symlink(target, filepath.Join(src.Container, "Message", "file-link.jpg")); err != nil {
		t.Fatal(err)
	}
	src.close()
	e := newEnv(t, src)
	e.allow(allowedJID)
	e.mustRun()
	if req := request(t, e, allowedJID, sid); req.Status == store.StatusDone || len(e.mediaFiles()) != 0 {
		t.Fatalf("request = %+v files = %v", req, e.mediaFiles())
	}
}

func TestMediaFileNameCannotEscapeMediaDir(t *testing.T) {
	titles := []string{"../../evil.jpg", "/etc/passwd", "a\x00b\nc.jpg", "..", ".hidden", "name with spaces & $(x).jpg", strings.Repeat("long", 100) + ".png"}
	for _, title := range titles {
		src, sid := mediaSource(t, title, "chats/a/file.bin")
		src.file("chats/a/file.bin", []byte("data"))
		src.close()
		e := newEnv(t, src)
		e.allow(allowedJID)
		e.mustRun()
		req := request(t, e, allowedJID, sid)
		if req.Status != store.StatusDone {
			t.Fatalf("title %q: request = %+v", title, req)
		}
		for _, r := range req.FileRel {
			ok := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-'
			if !ok {
				t.Fatalf("title %q gave file name %q with a character outside [A-Za-z0-9._-]", title, req.FileRel)
			}
		}
		files := e.mediaFiles()
		if len(files) != 1 || files[0] != req.FileRel || strings.HasPrefix(strings.TrimPrefix(req.FileRel, "1-"), ".") || len(req.FileRel) > 120 {
			t.Fatalf("title %q: files = %v rel = %q", title, files, req.FileRel)
		}
		if _, err := os.Stat(filepath.Join(e.Dir.Path(), "evil.jpg")); err == nil {
			t.Fatal("a file escaped the media folder")
		}
	}
}

func TestMediaLargerThanCapIsFailed(t *testing.T) {
	src, sid := mediaSource(t, "big.bin", "chats/a/big.bin")
	src.file("chats/a/big.bin", make([]byte, 64))
	src.close()
	e := newEnv(t, src)
	e.Cap = 10
	e.allow(allowedJID)
	e.mustRun()
	if req := request(t, e, allowedJID, sid); req.Status != store.StatusFailed || len(e.mediaFiles()) != 0 {
		t.Fatalf("request = %+v files = %v", req, e.mediaFiles())
	}
}

func TestWorkerChecksClaimedMessageBeforeCopying(t *testing.T) {
	src, sid := mediaSource(t, "a.jpg", "chats/a/a.jpg")
	src.file("chats/a/a.jpg", []byte("data"))
	src.close()
	e := newEnv(t, src)
	e.allow(allowedJID)
	e.mustRun()
	id := e.messageID(allowedJID, sid)
	q := e.queue()
	// The request names a message that no longer sits under this id.
	if err := q.Enqueue(id, allowedJID, "some-other-message"); err != nil {
		t.Fatal(err)
	}
	e.mustRun()
	req, _, _ := q.Result(id)
	if req.Status == store.StatusDone || len(e.mediaFiles()) != 0 {
		t.Fatalf("request = %+v files = %v", req, e.mediaFiles())
	}
}

func TestRemovedChatMediaFilesAndQueueRowsDeleted(t *testing.T) {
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
	e.allow(hiddenJID)
	e.mustRun()
	if files := e.mediaFiles(); len(files) != 0 {
		t.Fatalf("media files of a removed chat survived: %v", files)
	}
	if _, ok, _ := e.queue().Status(id); ok {
		t.Fatal("queue row of a removed chat survived")
	}
}

func TestStrayFilesInMediaFolderAreRemoved(t *testing.T) {
	src, _ := mediaSource(t, "a.jpg", "chats/a/a.jpg")
	src.close()
	e := newEnv(t, src)
	e.allow(allowedJID)
	e.mustRun()
	media := e.Dir.Join("media")
	_ = os.MkdirAll(media, 0o700)
	for _, n := range []string{"9999-orphan.jpg", "not-an-id.jpg"} {
		if err := os.WriteFile(filepath.Join(media, n), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	e.mustRun()
	if files := e.mediaFiles(); len(files) != 0 {
		t.Fatalf("stray files survived: %v", files)
	}
	_ = time.Now
}

func TestStaleWorkingRowFromCrashedRunIsRetried(t *testing.T) {
	src, sid := mediaSource(t, "a.jpg", "chats/a/a.jpg")
	src.file("chats/a/a.jpg", []byte("data"))
	src.close()
	e := newEnv(t, src)
	e.allow(allowedJID)
	e.mustRun()
	id := e.messageID(allowedJID, sid)
	q := e.queue()
	_ = q.Enqueue(id, allowedJID, sid)
	if _, ok, _ := q.Claim(); !ok {
		t.Fatal("claim failed")
	}
	e.mustRun()
	if req, _, _ := q.Result(id); req.Status != store.StatusDone {
		t.Fatalf("request = %+v", req)
	}
}

func TestSweepDoesNotFollowSymlinkedMediaFolder(t *testing.T) {
	src, _ := mediaSource(t, "a.jpg", "chats/a/a.jpg")
	src.close()
	e := newEnv(t, src)
	e.allow(allowedJID)
	e.mustRun()

	victim := t.TempDir()
	keep := filepath.Join(victim, "precious.txt")
	if err := os.WriteFile(keep, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	media := e.Dir.Join("media")
	_ = os.RemoveAll(media)
	if err := os.Symlink(victim, media); err != nil {
		t.Fatal(err)
	}
	e.mustRun()
	if _, err := os.Stat(keep); err != nil {
		t.Fatalf("a file behind a symlinked media folder was removed: %v", err)
	}
	if info, err := os.Lstat(media); err == nil && info.Mode()&os.ModeSymlink != 0 {
		t.Fatal("the symlinked media folder was left in place")
	}
}

func TestSweepDoesNotFollowSymlinkEntryInsideMediaFolder(t *testing.T) {
	src, _ := mediaSource(t, "a.jpg", "chats/a/a.jpg")
	src.close()
	e := newEnv(t, src)
	e.allow(allowedJID)
	e.mustRun()

	victim := t.TempDir()
	keep := filepath.Join(victim, "precious.txt")
	if err := os.WriteFile(keep, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	media := e.Dir.Join("media")
	if err := os.MkdirAll(media, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victim, filepath.Join(media, "stray-link")); err != nil {
		t.Fatal(err)
	}
	e.mustRun()
	if _, err := os.Stat(keep); err != nil {
		t.Fatalf("a file behind a symlink entry was removed: %v", err)
	}
	if files := e.mediaFiles(); len(files) != 0 {
		t.Fatalf("symlink entry survived: %v", files)
	}
}

func TestSymlinkedMessageFolderIsNotCopiedFrom(t *testing.T) {
	src, sid := mediaSource(t, "x.jpg", "secret.txt")
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(src.Container, "Message")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(src.Container, "Message")); err != nil {
		t.Fatal(err)
	}
	src.close()
	e := newEnv(t, src)
	e.allow(allowedJID)
	e.mustRun()
	req := request(t, e, allowedJID, sid)
	if req.Status == store.StatusDone || len(e.mediaFiles()) != 0 {
		t.Fatalf("request = %+v files = %v", req, e.mediaFiles())
	}
}

func TestSweepDeletesThroughOpenFolderWhenMediaIsSwappedForLink(t *testing.T) {
	src, _ := mediaSource(t, "a.jpg", "chats/a/a.jpg")
	src.close()
	e := newEnv(t, src)
	e.allow(allowedJID)
	e.mustRun()

	media := e.Dir.Join("media")
	if err := os.MkdirAll(media, 0o700); err != nil {
		t.Fatal(err)
	}
	victim := t.TempDir()
	for _, name := range []string{"stray.txt", "ChatStorage.sqlite"} {
		if err := os.WriteFile(filepath.Join(media, name), []byte("stray"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(victim, name), []byte("keep"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(media, "folder"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(victim, "folder"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(victim, "folder", "inner.txt"), []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	moved := e.Dir.Join("media-moved")
	swapped := false
	restore := desktopdb.SetBeforeSweepDelete(func() {
		if swapped {
			return
		}
		swapped = true
		if err := os.Rename(media, moved); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(victim, media); err != nil {
			t.Fatal(err)
		}
	})
	defer restore()
	_, _ = e.run()
	if !swapped {
		t.Fatal("the sweep hook did not run")
	}
	for _, rel := range []string{"stray.txt", "ChatStorage.sqlite", filepath.Join("folder", "inner.txt")} {
		if data, err := os.ReadFile(filepath.Join(victim, rel)); err != nil || string(data) != "keep" { //nolint:gosec // test temp directory
			t.Fatalf("%s behind the swapped link was removed: %v", rel, err)
		}
	}
	for _, name := range []string{"stray.txt", "ChatStorage.sqlite", "folder"} {
		if _, err := os.Lstat(filepath.Join(moved, name)); err == nil {
			t.Fatalf("%s in the folder that was listed was not removed", name)
		}
	}
}
