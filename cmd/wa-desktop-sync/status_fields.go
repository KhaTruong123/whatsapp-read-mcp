package main

import (
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/admin"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/store"
)

// stateNotes explain the states a person can fix or wait out. A terminal
// cannot test Full Disk Access itself, so status reports what the last
// background run found.
var stateNotes = map[string]string{
	"no_full_disk_access": "Full Disk Access is missing or no longer matches this binary. In System Settings > Privacy & Security > Full Disk Access, remove wa-desktop-sync from the list and add it again",
	"source_not_found":    "WhatsApp Desktop's database was not found; check that the app is installed and signed in",
	"source_busy":         "the app was using its database; the next run tries again",
	"schema_changed":      "the app's database layout changed; run status --schema to see the names that were found",
	"sync_running":        "another run was already going",
}

func statusCmd(e helperEnv, args []string) int {
	if len(args) == 1 && args[0] == "--schema" {
		return schemaCmd(e)
	}
	if len(args) != 0 {
		say(e.Err, usage)
		return exitUsage
	}
	return admin.Status(admin.StatusDeps{
		IO:    e.IO,
		Dir:   e.Dir,
		Agent: e.Agent,
		OpenCatalog: func() (admin.StatusCatalog, error) {
			c, err := store.OpenCatalog(e.Dir.MessagesDB(), nil)
			if err != nil {
				return nil, err
			}
			return c, nil
		},
		RouteFields: func() []admin.StatusField { return routeFields(e) },
		Zone:        e.Zone,
	})
}

func routeFields(e helperEnv) []admin.StatusField {
	cat, err := store.OpenCatalog(e.Dir.MessagesDB(), nil)
	if err != nil {
		return []admin.StatusField{{Key: "source_state", Value: "not run yet"}}
	}
	defer func() { _ = cat.Close() }()
	meta := func(k string) string { v, _, _ := cat.Meta(k); return v }

	state := meta("source_state")
	switch {
	case state == "":
		state = "not run yet"
	case stateNotes[state] != "":
		state += " (" + stateNotes[state] + ")"
	}
	degraded := "none"
	if d := strings.TrimSpace(meta("source_degraded")); d != "" {
		degraded = strings.ReplaceAll(d, ",", ", ")
	}
	lastRun := "never"
	if ms, err := strconv.ParseInt(meta("last_run_at"), 10, 64); err == nil && ms > 0 {
		zone := e.Zone
		if zone == nil {
			zone = time.Local
		}
		lastRun = time.UnixMilli(ms).In(zone).Format(time.RFC3339)
	}
	return []admin.StatusField{
		{Key: "source_state", Value: state},
		{Key: "degraded features", Value: degraded},
		{Key: "last sync run", Value: lastRun},
	}
}

// schemaCmd prints the table and column names the last sync saw in the
// Desktop database. Names only, never a value.
func schemaCmd(e helperEnv) int {
	cat, err := store.OpenCatalog(e.Dir.MessagesDB(), nil)
	var raw string
	if err == nil {
		defer func() { _ = cat.Close() }()
		raw, _, _ = cat.Meta("source_schema")
	}
	var tables map[string][]string
	if raw == "" || json.Unmarshal([]byte(raw), &tables) != nil || len(tables) == 0 {
		sayln(e.IO.Out, "No source schema is recorded yet. Let a background sync run once, then try again.")
		return admin.ExitFailed
	}
	names := make([]string, 0, len(tables))
	for t := range tables {
		names = append(names, t)
	}
	sort.Strings(names)
	for _, t := range names {
		cols := append([]string(nil), tables[t]...)
		sort.Strings(cols)
		sayf(e.IO.Out, "%s: %s\n", t, strings.Join(cols, ", "))
	}
	return admin.ExitOK
}
