// Package datadir owns the private folder where every binary keeps its files.
// There is deliberately no environment override: anything able to set the
// environment of wa-mcp must not be able to point it at another folder.
package datadir

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

const (
	dirMode  os.FileMode = 0o700
	fileMode os.FileMode = 0o600
)

// ErrSymlink is returned when the data folder itself is a symbolic link.
var ErrSymlink = errors.New("datadir: the data folder is a symbolic link")

// Dir is a data directory path.
type Dir struct{ path string }

// Default returns ~/Library/Application Support/whatsapp-read-mcp.
func Default() (Dir, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Dir{}, fmt.Errorf("find home directory: %w", err)
	}
	return Dir{path: filepath.Join(home, "Library", "Application Support", "whatsapp-read-mcp")}, nil
}

// At returns a Dir at an explicit path. Tests use it; binaries use Default.
func At(path string) Dir { return Dir{path: path} }

// Path returns the directory path.
func (d Dir) Path() string { return d.path }

// Join returns a path inside the directory.
func (d Dir) Join(name string) string { return filepath.Join(d.path, name) }

// MessagesDB is the message store.
func (d Dir) MessagesDB() string { return d.Join("messages.db") }

// MediaQueueDB is the media request queue.
func (d Dir) MediaQueueDB() string { return d.Join("media-queue.db") }

// AllowlistFile is the allowlist.
func (d Dir) AllowlistFile() string { return d.Join("allowlist.json") }

// LogFile is the log file of one binary.
func (d Dir) LogFile(binary string) string { return d.Join(filepath.Join("logs", binary+".log")) }

// Ensure creates the directory (and its logs folder) with mode 0700 and
// tightens any existing directory that is wider. A data folder that is a
// symbolic link is refused: a link could point it at a place other users can reach.
func (d Dir) Ensure() error {
	if info, err := os.Lstat(d.path); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return ErrSymlink
	}
	for _, p := range []string{d.path, d.Join("logs")} {
		if err := os.MkdirAll(p, dirMode); err != nil {
			return fmt.Errorf("create data directory: %w", err)
		}
		if err := os.Chmod(p, dirMode); err != nil {
			return fmt.Errorf("restrict data directory: %w", err)
		}
	}
	return nil
}

// CreateFile opens a file and sets mode 0600 afterwards, so the result does
// not depend on the process umask. Every file in the data directory is
// opened through this helper.
func CreateFile(path string, flag int) (*os.File, error) {
	f, err := os.OpenFile(path, flag, fileMode) // #nosec G304 -- paths come from Dir, not from users
	if err != nil {
		return nil, err
	}
	if err := f.Chmod(fileMode); err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}
