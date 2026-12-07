package main

import (
	"errors"
	"os"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/access"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/admin"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/allowlist"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/datadir"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/desktopdb"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/launchd"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/logx"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/store"
)

// ensureDataDir creates the private folder, and refuses a folder that is a
// symbolic link.
func ensureDataDir(e helperEnv) error {
	err := e.Dir.Ensure()
	switch {
	case errors.Is(err, datadir.ErrSymlink):
		sayln(e.Err, "The data folder is a symbolic link, so nothing was done. Remove the link and run again.")
	case err != nil:
		sayln(e.Err, "The data folder could not be created.")
	}
	return err
}

// syncCmd runs one sync and exits. A busy source or a run that overlaps
// another is normal, so it exits 0 and the next interval tries again.
func syncCmd(e helperEnv) int {
	if err := ensureDataDir(e); err != nil {
		return admin.ExitFailed
	}
	log, err := logx.OpenFile(e.Dir, logx.BinaryWaDesktopSync)
	if err != nil {
		sayln(e.Err, "The log file could not be opened.")
		return admin.ExitFailed
	}
	defer func() { _ = log.Close() }()

	res, runErr := desktopdb.Run(desktopdb.Config{
		SourcePath: e.SourcePath,
		Container:  e.Container,
		Dir:        e.Dir,
		Gate:       access.NewGate(e.Dir.AllowlistFile(), log),
		Log:        log,
		Now:        e.Now,
	})
	log.Event(logx.EventSyncResources, logx.Count(logx.KeyPeakRSSKB, int(e.PeakRSSKB())))
	if runErr == nil {
		sayf(e.Err, "sync: state=%s chats=%d copied=%d revoked=%d deleted=%d media_done=%d media_failed=%d\n",
			res.State, res.Chats, res.Messages, res.Revoked, res.Deleted, res.MediaDone, res.MediaFailed)
		return admin.ExitOK
	}
	sayf(e.Err, "sync: state=%s\n", res.State)
	if errors.Is(runErr, desktopdb.ErrSourceBusy) || errors.Is(runErr, desktopdb.ErrSyncRunning) {
		return admin.ExitOK
	}
	return admin.ExitFailed
}

// installCmd prepares the data folder and loads the background job.
// With --print-plist it only prints the plist: nothing is written or loaded.
func installCmd(e helperEnv, args []string) int {
	spec := launchd.Spec{Route: launchd.RouteDesktopSync, Binary: e.Binary, DataDir: e.Dir.Path()}
	if len(args) == 1 && args[0] == "--print-plist" {
		raw, err := launchd.Render(spec)
		if err != nil {
			sayln(e.Err, "The plist could not be built.")
			return admin.ExitFailed
		}
		_, _ = e.IO.Out.Write(raw)
		return admin.ExitOK
	}
	if len(args) != 0 {
		say(e.Err, usage)
		return exitUsage
	}
	if err := ensureDataDir(e); err != nil {
		return admin.ExitFailed
	}
	q, err := store.OpenQueue(e.Dir.MediaQueueDB(), nil)
	if err != nil {
		sayln(e.Err, "The media queue could not be created.")
		return admin.ExitFailed
	}
	_ = q.Close()
	// launchd watches this file, so it must exist before the job is loaded.
	if _, err := os.Lstat(e.Dir.AllowlistFile()); errors.Is(err, os.ErrNotExist) {
		if err := allowlist.Save(e.Dir.AllowlistFile(), allowlist.List{Version: 1}); err != nil {
			sayln(e.Err, "The allowlist could not be created.")
			return admin.ExitFailed
		}
	}
	if err := e.Agent.Install(spec); err != nil {
		sayln(e.Err, "The background job could not be installed.")
		return admin.ExitFailed
	}
	sayf(e.IO.Out, "Installed %s. It runs every %d seconds and when the allowlist or the media queue changes.\n",
		e.Agent.Label, launchd.SyncIntervalSeconds)
	return admin.ExitOK
}

func uninstallCmd(e helperEnv) int {
	if err := e.Agent.Uninstall(); err != nil {
		sayln(e.Err, "The background job could not be removed.")
		return admin.ExitFailed
	}
	sayf(e.IO.Out, "Removed %s. The data folder was left in place.\n", e.Agent.Label)
	return admin.ExitOK
}
