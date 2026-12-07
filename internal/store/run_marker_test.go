package store_test

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/logx"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/store"
)

const runMarkerName = "messages.db.running"

func TestWriterKeepsRunMarkerWhileOpenAndRemovesItOnCleanClose(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "messages.db")
	marker := filepath.Join(dir, runMarkerName)
	w, err := store.OpenWriter(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(marker)
	if err != nil {
		t.Fatalf("no run marker while the writer is open: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("run marker mode = %v", info.Mode().Perm())
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(marker); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("run marker still there after a clean close: %v", err)
	}
}

func TestRunMarkerLeftByCrashEmptiesMessagesDBInPlace(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "messages.db")
	fillWriter(t, path)
	before, _ := os.Stat(path)
	if err := os.WriteFile(filepath.Join(dir, runMarkerName), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	w, err := store.OpenWriter(path, logx.New(&buf))
	if err != nil {
		t.Fatalf("open after a crash = %v", err)
	}
	if _, ok, err := w.Meta("wm:a@g.us"); err != nil || ok {
		t.Fatalf("the store kept a watermark after a crash: %v %v", ok, err)
	}
	if _, err := w.MessageID("a@g.us", "1"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("the store kept a message after a crash: %v", err)
	}
	after, _ := os.Stat(path)
	if !os.SameFile(before, after) {
		t.Fatal("the store was replaced instead of emptied in place")
	}
	if !bytes.Contains(buf.Bytes(), []byte(`"code":"store_rebuilt"`)) {
		t.Fatalf("no rebuild event in the log: %s", buf.String())
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(dir, runMarkerName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("run marker survived the recovery run: %v", err)
	}

	// The run after the recovery run is normal again and keeps its data.
	fillWriter(t, path)
	w, err = store.OpenWriter(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = w.Close() }()
	if v, ok, err := w.Meta("wm:a@g.us"); err != nil || !ok || v != "3000" {
		t.Fatalf("a clean run lost its data: %q %v %v", v, ok, err)
	}
}

func TestRunMarkerThatIsALinkIsRemovedNotFollowed(t *testing.T) {
	dir := t.TempDir()
	victim := filepath.Join(t.TempDir(), "victim.txt")
	if err := os.WriteFile(victim, []byte("keep me"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victim, filepath.Join(dir, runMarkerName)); err != nil {
		t.Fatal(err)
	}
	w, err := store.OpenWriter(filepath.Join(dir, "messages.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = w.Close()
	got, err := os.ReadFile(victim) //nolint:gosec // path is inside the test temp directory
	if err != nil || string(got) != "keep me" {
		t.Fatalf("link target changed: %q %v", got, err)
	}
	if _, err := os.Lstat(filepath.Join(dir, runMarkerName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("link marker still there: %v", err)
	}
}

// The child commits staged batches in a loop and is killed without warning.
// Whatever state the file is left in, the next open must not serve it.
func TestKilledWriterProcessLeavesNoServedInconsistency(t *testing.T) {
	if dir := os.Getenv("WA_TEST_KILL_CHILD_DIR"); dir != "" {
		killChild(dir)
		return
	}
	for i := 0; i < 15; i++ {
		dir := t.TempDir()
		cmd := exec.Command(os.Args[0], "-test.run=^TestKilledWriterProcessLeavesNoServedInconsistency$") //nolint:gosec // re-runs this test binary
		cmd.Env = append(os.Environ(), "WA_TEST_KILL_CHILD_DIR="+dir)
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		line, _ := bufio.NewReader(out).ReadString('\n')
		if line != "ready\n" {
			_ = cmd.Process.Kill()
			t.Fatalf("child did not start: %q", line)
		}
		time.Sleep(time.Duration(20+i*13) * time.Millisecond)
		_ = cmd.Process.Kill()
		_ = cmd.Wait()

		w, err := store.OpenWriter(filepath.Join(dir, "messages.db"), nil)
		if err != nil {
			t.Fatalf("run %d: open after kill = %v", i, err)
		}
		if _, ok, err := w.Meta("wm"); err != nil || ok {
			t.Fatalf("run %d: store after a killed run still serves a watermark: %v %v", i, ok, err)
		}
		_ = w.Close()
	}
}

func killChild(dir string) {
	w, err := store.OpenWriter(filepath.Join(dir, "messages.db"), nil)
	if err != nil {
		os.Exit(2)
	}
	fmt.Println("ready")
	for n := 1; ; n++ {
		if err := w.BeginStage(); err != nil {
			os.Exit(3)
		}
		for j := 0; j < 200; j++ {
			_ = w.UpsertChat(store.Chat{JID: fmt.Sprintf("c%d@g.us", j), Name: fmt.Sprint(n), Kind: "group", LastMessageAt: int64(n)})
		}
		_ = w.SetMeta("wm", fmt.Sprint(n))
		if err := w.CommitStage(); err != nil {
			os.Exit(4)
		}
	}
}
