package admin

import (
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/allowlist"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/datadir"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/store"
)

// StatusField is one route-specific line.
type StatusField struct{ Key, Value string }

// StatusCatalog is the read-only view status needs.
type StatusCatalog interface {
	Stats(jids []string) (map[string]store.ChatStat, error)
	Meta(key string) (string, bool, error)
	Close() error
}

// LoadedChecker tells whether launchd has the agent loaded.
type LoadedChecker interface{ IsLoaded() (bool, error) }

// StatusDeps are the inputs of status.
type StatusDeps struct {
	IO          IO
	Dir         datadir.Dir
	Agent       LoadedChecker
	OpenCatalog func() (StatusCatalog, error)
	// RouteFields adds the route's own lines (login state, source readable, ...).
	RouteFields func() []StatusField
	Zone        *time.Location
}

// MetaLastIngest is the meta key the ingest side updates after each batch (Unix milliseconds).
const MetaLastIngest = "last_ingest_at"

func formatTime(ms int64, zone *time.Location) string {
	if ms <= 0 {
		return "never"
	}
	return time.UnixMilli(ms).In(zone).Format(time.RFC3339)
}

// permissionsOK checks the folder is 0700 and every file in it and in logs/ is 0600.
func permissionsOK(dir string) (bool, error) {
	info, err := os.Stat(dir)
	if err != nil {
		return false, err
	}
	if info.Mode().Perm() != 0o700 {
		return false, nil
	}
	ok := true
	for _, sub := range []string{dir, filepath.Join(dir, "logs")} {
		entries, err := os.ReadDir(sub)
		if err != nil {
			if sub != dir {
				continue
			}
			return false, err
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			fi, err := e.Info()
			if err != nil {
				return false, err
			}
			if fi.Mode().Type() == fs.ModeSymlink || fi.Mode().Perm() != 0o600 {
				ok = false
			}
		}
	}
	return ok, nil
}

// Status prints counts and times only; never message text, chat names or JIDs.
func Status(d StatusDeps) int {
	out := d.IO.Out
	zone := d.Zone
	if zone == nil {
		zone = time.Local
	}
	sayf(out, "data folder: %s\n", d.Dir.Path())
	if ok, err := permissionsOK(d.Dir.Path()); err != nil {
		say(out, "permissions: folder missing or unreadable")
		return ExitFailed
	} else if ok {
		say(out, "permissions: ok")
	} else {
		say(out, "permissions: too wide (folder must be 0700, files 0600)")
	}

	list, err := allowlist.Load(d.Dir.AllowlistFile())
	if err != nil {
		say(out, "allowlist: unreadable (Claude can read nothing)")
	} else {
		sayf(out, "allowlist: %d chat(s)\n", len(list.Chats))
	}

	cat, cerr := d.OpenCatalog()
	if cerr != nil {
		say(out, "message store: cannot be opened")
	} else {
		defer func() { _ = cat.Close() }()
		jids := make([]string, 0, len(list.Chats))
		for _, e := range list.Chats {
			jids = append(jids, e.JID)
		}
		stats, serr := cat.Stats(jids)
		if serr != nil {
			say(out, "message counts: query failed")
		} else {
			for i, e := range list.Chats {
				s := stats[e.JID]
				sayf(out, "allowed chat %d: %d message(s), newest %s\n", i+1, s.MessageCount, formatTime(s.NewestAt, zone))
			}
		}
		if v, ok, merr := cat.Meta(MetaLastIngest); merr == nil && ok {
			if ms, perr := strconv.ParseInt(v, 10, 64); perr == nil {
				sayf(out, "last ingest: %s\n", formatTime(ms, zone))
			} else {
				say(out, "last ingest: unknown")
			}
		} else {
			say(out, "last ingest: never")
		}
	}

	if loaded, lerr := d.Agent.IsLoaded(); lerr != nil {
		say(out, "background agent: unknown")
	} else if loaded {
		say(out, "background agent: loaded")
	} else {
		say(out, "background agent: not loaded")
	}
	if d.RouteFields != nil {
		for _, f := range d.RouteFields() {
			sayf(out, "%s: %s\n", f.Key, f.Value)
		}
	}
	return ExitOK
}
