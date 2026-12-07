package main

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/admin"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/datadir"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/launchd"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/store"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/testfixture"
)

// fakeCtl stands in for launchctl; nothing here ever loads a real job.
type fakeCtl struct {
	loaded bool
	calls  []string
}

func (f *fakeCtl) Bootstrap(domain, _ string) error {
	f.calls = append(f.calls, "bootstrap "+domain)
	f.loaded = true
	return nil
}

func (f *fakeCtl) Bootout(target string) error {
	f.calls = append(f.calls, "bootout "+target)
	f.loaded = false
	return nil
}

func (f *fakeCtl) IsLoaded(string) (bool, error) { return f.loaded, nil }

type harness struct {
	helperEnv
	out *bytes.Buffer
	ctl *fakeCtl
	// container is a synthetic stand-in for the Desktop app's group container.
	container string
}

// newHarness builds a helperEnv whose every path sits under one temp folder.
// With seed, the data folder holds the synthetic message store.
func newHarness(t *testing.T, input string, terminal, seed bool) *harness {
	t.Helper()
	base := t.TempDir()
	dir := datadir.At(filepath.Join(base, "Application Support", "whatsapp-read-mcp"))
	if seed {
		f := testfixture.New(t, nil)
		if err := os.MkdirAll(filepath.Dir(dir.Path()), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(f.Dir.Path(), dir.Path()); err != nil {
			t.Fatal(err)
		}
	} else if err := dir.Ensure(); err != nil {
		t.Fatal(err)
	}
	container := filepath.Join(base, "Group Containers", "group.test.shared")
	if err := os.MkdirAll(filepath.Join(container, "Message"), 0o700); err != nil {
		t.Fatal(err)
	}
	ctl := &fakeCtl{}
	out := &bytes.Buffer{}
	return &harness{
		helperEnv: helperEnv{
			IO:         admin.IO{In: strings.NewReader(input), Out: out, IsTerminal: func() bool { return terminal }},
			Err:        out,
			Dir:        dir,
			Agent:      &launchd.Agent{Label: launchd.LabelDesktopSync, AgentsDir: filepath.Join(base, "LaunchAgents"), UID: 501, Ctl: ctl},
			Binary:     "/opt/test/bin/wa-desktop-sync",
			SourcePath: filepath.Join(container, "ChatStorage.sqlite"),
			Container:  container,
			Zone:       time.UTC,
			Now:        func() time.Time { return time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC) },
			PeakRSSKB:  func() int64 { return 12345 },
		},
		out: out, ctl: ctl, container: container,
	}
}

func (h *harness) run(args ...string) int { return run(args, h.helperEnv) }

// treeHash hashes every file name, mode and content under root.
func treeHash(t *testing.T, root string) string {
	t.Helper()
	h := sha256.New()
	var paths []string
	err := filepath.WalkDir(root, func(p string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		paths = append(paths, p)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(paths)
	for _, p := range paths {
		info, err := os.Lstat(p)
		if err != nil {
			t.Fatal(err)
		}
		h.Write([]byte(p + info.Mode().String()))
		if info.Mode().IsRegular() {
			raw, err := os.ReadFile(p) //nolint:gosec // paths walked under a temp folder
			if err != nil && !errors.Is(err, fs.ErrPermission) {
				t.Fatal(err)
			}
			h.Write(raw)
		}
	}
	return string(h.Sum(nil))
}

func setMeta(t *testing.T, dir datadir.Dir, kv map[string]string) {
	t.Helper()
	w, err := store.OpenWriter(dir.MessagesDB(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = w.Close() }()
	for k, v := range kv {
		if err := w.SetMeta(k, v); err != nil {
			t.Fatal(err)
		}
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path) //nolint:gosec // temp path from the test
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
