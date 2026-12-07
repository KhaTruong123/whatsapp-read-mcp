package datadir

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// ErrLinked is returned when a file inside the data folder is a link, or has
// more than one hard link. A process that holds Full Disk Access must never
// write through such an entry, because the other end can be any file the user
// can reach.
var ErrLinked = errors.New("datadir: path is a link or has more than one hard link")

// Root is the data folder, opened once after the folder itself was checked.
// Every name given to it is resolved inside the folder: a link that leads out
// of the folder is refused by the operating system call, and the last part of
// a name is never followed.
type Root struct {
	r    *os.Root
	path string
}

// OpenRoot opens the data folder. It refuses a folder that is a link, and a
// folder that was swapped between the check and the open.
func (d Dir) OpenRoot() (*Root, error) {
	return openRootAt(d.path)
}

func openRootAt(path string) (*Root, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, ErrSymlink
	}
	if !info.IsDir() {
		return nil, ErrLinked
	}
	r, err := os.OpenRoot(path)
	if err != nil {
		return nil, err
	}
	opened, err := r.Stat(".")
	if err != nil || !os.SameFile(info, opened) {
		_ = r.Close()
		return nil, ErrLinked
	}
	return &Root{r: r, path: path}, nil
}

// OpenRootAt opens a folder the same way OpenRoot does. Tests and callers that
// only hold a file path use it with the folder part of the path.
func OpenRootAt(path string) (*Root, error) { return openRootAt(path) }

// Join returns the path of a name inside the folder, for APIs that only take a
// path. A path built this way is safe to hand over only after CheckSQLiteFiles.
func (r *Root) Join(name string) string { return filepath.Join(r.path, name) }

// Clone opens a second handle on the same folder. The clone is closed on its
// own, so it can outlive the handle it was made from.
func (r *Root) Clone() (*Root, error) {
	c, err := r.r.OpenRoot(".")
	if err != nil {
		return nil, err
	}
	return &Root{r: c, path: r.path}, nil
}

// Close closes the folder handle.
func (r *Root) Close() error { return r.r.Close() }

// Raw returns the underlying os.Root for operations that need no extra checks,
// such as listing and deleting.
func (r *Root) Raw() *os.Root { return r.r }

// notLinked reports whether info describes a regular file with one hard link.
func notLinked(info os.FileInfo) bool {
	if !info.Mode().IsRegular() {
		return false
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && st.Nlink == 1
}

// OpenFile opens a file inside the folder with mode 0600. It refuses a link
// at the last part of the name and a file with more than one hard link. The
// checks run before anything is created, truncated or changed, so a refused
// entry is left exactly as it was. O_TRUNC is applied only after the opened
// file passed the checks.
func (r *Root) OpenFile(name string, flag int) (*os.File, error) {
	if info, err := r.r.Lstat(name); err == nil {
		if !notLinked(info) {
			return nil, ErrLinked
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	f, err := r.r.OpenFile(name, flag&^os.O_TRUNC|syscall.O_NOFOLLOW, fileMode)
	if err != nil {
		if errors.Is(err, syscall.ELOOP) {
			return nil, ErrLinked
		}
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	if !notLinked(info) {
		_ = f.Close()
		return nil, ErrLinked
	}
	if err := f.Chmod(fileMode); err != nil {
		_ = f.Close()
		return nil, err
	}
	if flag&os.O_TRUNC != 0 {
		if err := f.Truncate(0); err != nil {
			_ = f.Close()
			return nil, err
		}
	}
	return f, nil
}

// OpenReadOnly opens an existing file inside the folder for reading. Like
// OpenFile it refuses a link at the last part of the name and a file with more
// than one hard link, and it changes nothing.
func (r *Root) OpenReadOnly(name string) (*os.File, error) {
	info, err := r.r.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !notLinked(info) {
		return nil, ErrLinked
	}
	// O_NONBLOCK keeps the open from waiting on a named pipe that took the
	// place of the file after the Lstat; it is cleared once the handle is
	// known to be a regular file.
	f, err := r.r.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		if errors.Is(err, syscall.ELOOP) {
			return nil, ErrLinked
		}
		return nil, err
	}
	opened, err := f.Stat()
	if err != nil || !notLinked(opened) || !os.SameFile(info, opened) {
		_ = f.Close()
		return nil, ErrLinked
	}
	if err := syscall.SetNonblock(int(f.Fd()), false); err != nil { //nolint:gosec // a file descriptor fits in int
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

// CheckSQLiteFiles requires that a SQLite file and its -journal, -wal and -shm
// siblings are each absent or a regular file with one hard link. SQLite opens
// these by path and follows links, so this runs before every open.
func (r *Root) CheckSQLiteFiles(name string) error {
	for _, n := range []string{name, name + "-journal", name + "-wal", name + "-shm"} {
		info, err := r.r.Lstat(n)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if !notLinked(info) {
			return ErrLinked
		}
	}
	return nil
}

// OpenSubdir opens a folder inside the data folder as its own Root. A link in
// its place is refused. With create set, a missing folder is made with mode
// 0700. The returned handle keeps pointing at the folder that was checked, so
// swapping the name for a link afterwards cannot redirect later writes.
func (r *Root) OpenSubdir(name string, create bool) (*Root, error) {
	info, err := r.r.Lstat(name)
	if errors.Is(err, os.ErrNotExist) && create {
		if err := r.r.Mkdir(name, dirMode); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, fmt.Errorf("create folder: %w", err)
		}
		info, err = r.r.Lstat(name)
	}
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, ErrLinked
	}
	sub, err := r.r.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	opened, err := sub.Stat(".")
	if err != nil || !os.SameFile(info, opened) {
		_ = sub.Close()
		return nil, ErrLinked
	}
	if opened.Mode().Perm() != dirMode {
		if err := r.r.Chmod(name, dirMode); err != nil {
			_ = sub.Close()
			return nil, err
		}
	}
	return &Root{r: sub, path: filepath.Join(r.path, name)}, nil
}
