// Package allowlist reads and writes the list of chats that Claude may read.
package allowlist

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

// ErrUnreadable means the file exists but cannot be trusted: bad JSON, wrong
// owner, or permissions wider than 0600. Callers must treat it as "allow nothing".
var ErrUnreadable = errors.New("allowlist unreadable")

// Entry is one allowed chat.
type Entry struct {
	JID     string `json:"jid"`
	Label   string `json:"label"`
	AddedAt string `json:"added_at"`
}

// List is the file content.
type List struct {
	Version int     `json:"version"`
	Chats   []Entry `json:"chats"`
}

// Load reads the allowlist. A missing file is an empty list. A link in place
// of the file, or a file with more than one hard link, is never followed: the
// file is opened without following links and every check runs on the open
// handle.
func Load(path string) (List, error) {
	linfo, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return List{Version: 1}, nil
	}
	if err != nil || !linfo.Mode().IsRegular() {
		return List{}, ErrUnreadable
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0) // #nosec G304 -- path is the allowlist location chosen by the caller
	if err != nil {
		return List{}, ErrUnreadable
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 || !os.SameFile(linfo, info) {
		return List{}, ErrUnreadable
	}
	if st, ok := info.Sys().(*syscall.Stat_t); !ok || int(st.Uid) != os.Getuid() || st.Nlink != 1 {
		return List{}, ErrUnreadable
	}
	// The open used O_NONBLOCK so a named pipe cannot hold it; the handle is a
	// regular file now, so reads can block normally again.
	if err := syscall.SetNonblock(int(f.Fd()), false); err != nil { //nolint:gosec // a file descriptor fits in int
		return List{}, ErrUnreadable
	}
	raw, err := io.ReadAll(f)
	if err != nil {
		return List{}, ErrUnreadable
	}
	var l List
	if err := json.Unmarshal(raw, &l); err != nil {
		return List{}, ErrUnreadable
	}
	return l, nil
}

// Save writes the list atomically: a private temp file in the same folder,
// fsync, then rename over the target.
func Save(path string, l List) error {
	if l.Version == 0 {
		l.Version = 1
	}
	raw, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return fmt.Errorf("encode allowlist: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".allowlist-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp allowlist: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := func() { _ = tmp.Close(); _ = os.Remove(tmpName) }
	if err := tmp.Chmod(0o600); err != nil {
		cleanup()
		return fmt.Errorf("restrict temp allowlist: %w", err)
	}
	if _, err := tmp.Write(raw); err != nil {
		cleanup()
		return fmt.Errorf("write temp allowlist: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return fmt.Errorf("sync temp allowlist: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("close temp allowlist: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("replace allowlist: %w", err)
	}
	return nil
}
