package desktopdb

import "github.com/KhaTruong123/whatsapp-read-mcp/internal/store"

// SetAfterSourceOpen runs f while a sync holds the source open, before it
// reads any row. The returned func restores the previous hook.
func SetAfterSourceOpen(f func()) (restore func()) {
	old := afterSourceOpen
	afterSourceOpen = f
	return func() { afterSourceOpen = old }
}

// SetBeforeSweepDelete runs f after the media sweep has listed the folder and
// before it deletes anything. The returned func restores the previous hook.
func SetBeforeSweepDelete(f func()) (restore func()) {
	old := beforeSweepDelete
	beforeSweepDelete = f
	return func() { beforeSweepDelete = old }
}

// SourceTempStore opens the source the way a run does and returns its
// temp_store setting (2 means memory).
func SourceTempStore(path string) (int, error) {
	src, err := openSource(path)
	if err != nil {
		return 0, err
	}
	defer src.close()
	var v int
	err = src.tx.QueryRow(`PRAGMA temp_store`).Scan(&v)
	return v, err
}

// SetAfterMediaDirOpen runs f after a copy has opened the media folder and
// before it writes anything. The returned func restores the previous hook.
func SetAfterMediaDirOpen(f func()) (restore func()) {
	old := afterMediaDirOpen
	afterMediaDirOpen = f
	return func() { afterMediaDirOpen = old }
}

// SetCompactStore replaces the compaction step of a run. The returned func
// restores the previous one.
func SetCompactStore(f func(*store.Writer) error) (restore func()) {
	old := compactStore
	compactStore = f
	return func() { compactStore = old }
}
