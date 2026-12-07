package main

import (
	"io/fs"
	"path/filepath"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/admin"
)

// wipeCmd deletes the data folder and the background job after a typed WIPE.
// It never touches WhatsApp Desktop or its data; the one step left for the
// person is to drop the helper from the Full Disk Access list.
func wipeCmd(e helperEnv) int {
	var files int
	var bytes int64
	route := admin.RouteStep{
		// Runs after the job is stopped and before anything is deleted, so the
		// counts printed afterwards describe what was removed.
		BeforeDelete: func() error {
			files, bytes = measureTree(e.Dir.Path())
			return nil
		},
	}
	deps := admin.WipeDeps{
		IO:          e.IO,
		Dir:         e.Dir,
		ExpectedDir: e.Dir,
		SupportRoot: filepath.Dir(e.Dir.Path()),
		Agent:       e.Agent,
		AgentLabel:  e.Agent.Label,
		PlistPath:   e.Agent.PlistPath(),
		Route:       route,
	}
	code := admin.Wipe(deps)
	if code == admin.ExitOK {
		sayf(e.IO.Out, "Removed: LaunchAgent %s, %s (%d files, %.1f MB). WhatsApp Desktop and its data were not touched. "+
			"To finish: System Settings > Privacy & Security > Full Disk Access, select wa-desktop-sync, click minus.\n",
			e.Agent.Label, e.Dir.Path(), files, float64(bytes)/(1<<20))
	}
	return code
}

// measureTree counts regular files and their total size.
func measureTree(root string) (files int, bytes int64) {
	_ = filepath.WalkDir(root, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, ierr := d.Info(); ierr == nil && info.Mode().IsRegular() {
			files++
			bytes += info.Size()
		}
		return nil
	})
	return files, bytes
}
