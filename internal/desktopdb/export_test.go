package desktopdb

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
