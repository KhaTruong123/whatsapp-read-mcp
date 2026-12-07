// Package launchd renders and installs the per-user LaunchAgent that keeps the
// ingest process running in the background.
package launchd

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// Route selects which ingest process the agent runs.
type Route string

const (
	// RouteBridge runs the linked-device bridge and restarts it after a crash.
	RouteBridge Route = "bridge"
	// RouteDesktopSync runs the Desktop database sync every minute and when its inputs change.
	RouteDesktopSync Route = "desktop-sync"
)

// Labels of the two agents.
const (
	LabelBridge      = "local.whatsapp-read-mcp.bridge"
	LabelDesktopSync = "local.whatsapp-read-mcp.desktop-sync"
)

const (
	// MemoryLimit is the soft Go heap limit given to the background process.
	MemoryLimit = "90MiB"
	// SyncIntervalSeconds is the desktop-sync run interval.
	SyncIntervalSeconds = 60
)

// Spec is everything the plist needs.
type Spec struct {
	Route   Route
	Binary  string // absolute path of the binary
	DataDir string // absolute path of the private data directory
}

// Label returns the agent label of the route.
func (s Spec) Label() (string, error) {
	switch s.Route {
	case RouteBridge:
		return LabelBridge, nil
	case RouteDesktopSync:
		return LabelDesktopSync, nil
	}
	return "", errors.New("launchd: unknown route")
}

func (s Spec) validate() error {
	if _, err := s.Label(); err != nil {
		return err
	}
	if !filepath.IsAbs(s.Binary) || !filepath.IsAbs(s.DataDir) {
		return errors.New("launchd: binary and data directory must be absolute paths")
	}
	return nil
}

func (s Spec) subcommand() string {
	if s.Route == RouteBridge {
		return "run"
	}
	return "sync"
}

// LogPath is where launchd sends stdout and stderr.
func (s Spec) LogPath() string { return filepath.Join(s.DataDir, "logs", "launchd.log") }

// Render returns the plist XML.
func Render(s Spec) ([]byte, error) {
	if err := s.validate(); err != nil {
		return nil, err
	}
	label, _ := s.Label()
	var b bytes.Buffer
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">` + "\n")
	b.WriteString("<plist version=\"1.0\">\n<dict>\n")
	str := func(key, val string) error {
		b.WriteString("\t<key>" + key + "</key>\n\t<string>")
		if err := xml.EscapeText(&b, []byte(val)); err != nil {
			return fmt.Errorf("escape plist value: %w", err)
		}
		b.WriteString("</string>\n")
		return nil
	}
	strItem := func(val string) error {
		b.WriteString("\t\t<string>")
		if err := xml.EscapeText(&b, []byte(val)); err != nil {
			return fmt.Errorf("escape plist value: %w", err)
		}
		b.WriteString("</string>\n")
		return nil
	}
	if err := str("Label", label); err != nil {
		return nil, err
	}
	b.WriteString("\t<key>ProgramArguments</key>\n\t<array>\n")
	for _, a := range []string{s.Binary, s.subcommand()} {
		if err := strItem(a); err != nil {
			return nil, err
		}
	}
	b.WriteString("\t</array>\n")
	b.WriteString("\t<key>RunAtLoad</key>\n\t<true/>\n")
	if s.Route == RouteBridge {
		b.WriteString("\t<key>KeepAlive</key>\n\t<dict>\n\t\t<key>SuccessfulExit</key>\n\t\t<false/>\n\t</dict>\n")
	} else {
		fmt.Fprintf(&b, "\t<key>StartInterval</key>\n\t<integer>%d</integer>\n", SyncIntervalSeconds)
		b.WriteString("\t<key>WatchPaths</key>\n\t<array>\n")
		for _, p := range []string{filepath.Join(s.DataDir, "media-queue.db"), filepath.Join(s.DataDir, "allowlist.json")} {
			if err := strItem(p); err != nil {
				return nil, err
			}
		}
		b.WriteString("\t</array>\n")
	}
	if err := str("ProcessType", "Background"); err != nil {
		return nil, err
	}
	b.WriteString("\t<key>EnvironmentVariables</key>\n\t<dict>\n\t\t<key>GOMEMLIMIT</key>\n\t\t<string>" + MemoryLimit + "</string>\n\t</dict>\n")
	if err := str("StandardOutPath", s.LogPath()); err != nil {
		return nil, err
	}
	if err := str("StandardErrorPath", s.LogPath()); err != nil {
		return nil, err
	}
	b.WriteString("</dict>\n</plist>\n")
	if strings.Contains(b.String(), "\x00") {
		return nil, errors.New("launchd: invalid character in plist")
	}
	return b.Bytes(), nil
}
