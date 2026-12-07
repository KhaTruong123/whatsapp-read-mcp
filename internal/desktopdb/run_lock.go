package desktopdb

import (
	"errors"
	"os"
	"strings"
	"syscall"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/datadir"
)

// lockRun takes an exclusive lock on <data dir>/sync.lock so two sync runs
// never overlap. The kernel drops the lock when the process exits, so a crash
// leaves nothing to clean up. A held lock returns ErrSyncRunning.
func lockRun(dir datadir.Dir) (unlock func(), err error) {
	f, err := datadir.CreateFile(dir.Join("sync.lock"), os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW)
	if err != nil {
		return nil, ErrStore
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil { //nolint:gosec // a file descriptor fits in int
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrSyncRunning
		}
		return nil, ErrStore
	}
	return func() { _ = f.Close() }, nil
}

// removeLeftoverSnapshots deletes the snapshot-* folders that older builds
// copied the source into. Deletion goes through an os.Root on the data folder,
// so a link inside or in place of such a folder is removed, never followed.
func removeLeftoverSnapshots(dir string) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return
	}
	defer func() { _ = root.Close() }()
	d, err := root.Open(".")
	if err != nil {
		return
	}
	entries, err := d.ReadDir(-1)
	_ = d.Close()
	if err != nil {
		return
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "snapshot-") {
			_ = root.RemoveAll(e.Name())
		}
	}
}
