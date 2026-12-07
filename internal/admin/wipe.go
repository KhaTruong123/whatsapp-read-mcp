package admin

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/datadir"
)

// BackgroundAgent is the launchd agent that wipe stops and removes.
type BackgroundAgent interface {
	Bootout() error
	Remove() error
}

// RouteStep is the part of wipe that depends on how messages get in.
type RouteStep struct {
	// PlanLine is printed in the list of what will happen (empty for none).
	PlanLine string
	// BeforeDelete runs after the agent stops and before any file is deleted (nil for none).
	BeforeDelete func() error
	// FailureNote is printed when BeforeDelete fails: the manual step to do instead.
	FailureNote string
	// AfterNotes are printed at the end: steps only the person can do.
	AfterNotes []string
}

// WipeDeps are the inputs of wipe.
type WipeDeps struct {
	IO IO
	// Dir is the folder to delete. It must equal ExpectedDir and sit inside SupportRoot.
	Dir datadir.Dir
	// ExpectedDir is datadir.Default() in production.
	ExpectedDir datadir.Dir
	// SupportRoot is ~/Library/Application Support in production.
	SupportRoot string
	Agent       BackgroundAgent
	AgentLabel  string
	PlistPath   string
	Route       RouteStep
}

// NewWipeDeps fills the production safety fields: the expected folder is the
// default data directory under ~/Library/Application Support.
func NewWipeDeps(io IO, agent BackgroundAgent, label, plistPath string, route RouteStep) (WipeDeps, error) {
	def, err := datadir.Default()
	if err != nil {
		return WipeDeps{}, err
	}
	return WipeDeps{
		IO: io, Dir: def, ExpectedDir: def, SupportRoot: filepath.Dir(def.Path()),
		Agent: agent, AgentLabel: label, PlistPath: plistPath, Route: route,
	}, nil
}

// checkDeletable refuses any folder that is not the expected data directory.
func (d WipeDeps) checkDeletable() error {
	path := filepath.Clean(d.Dir.Path())
	if path == "." || path != filepath.Clean(d.ExpectedDir.Path()) {
		return errors.New("path is not the expected data directory")
	}
	root := filepath.Clean(d.SupportRoot)
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return errors.New("path is not under the application support folder")
	}
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return errors.New("path is not a plain directory")
	}
	return nil
}

// describeDir lists top-level files with sizes and folders as counts, never their names inside.
func describeDir(path string) []string {
	entries, err := os.ReadDir(path)
	if err != nil {
		return []string{"  (the folder does not exist)"}
	}
	var lines []string
	for _, e := range entries {
		full := filepath.Join(path, e.Name())
		if e.IsDir() {
			files, bytes := 0, int64(0)
			_ = filepath.WalkDir(full, func(_ string, de fs.DirEntry, err error) error {
				if err != nil || de.IsDir() {
					return nil
				}
				if info, ierr := de.Info(); ierr == nil {
					files++
					bytes += info.Size()
				}
				return nil
			})
			lines = append(lines, fmt.Sprintf("  %s/  (%d files, %d bytes)", e.Name(), files, bytes))
			continue
		}
		size := int64(0)
		if info, err := e.Info(); err == nil {
			size = info.Size()
		}
		lines = append(lines, fmt.Sprintf("  %s  (%d bytes)", e.Name(), size))
	}
	sort.Strings(lines)
	if len(lines) == 0 {
		lines = []string{"  (the folder is empty)"}
	}
	return lines
}

// Wipe removes the data directory and the LaunchAgent after a typed WIPE.
// Order: stop the agent, run the route step, delete the folder, delete the plist.
func Wipe(d WipeDeps) int {
	out := d.IO.Out
	if !d.IO.requireTerminal() {
		return ExitNoTerminal
	}
	if err := d.checkDeletable(); err != nil {
		sayf(out, "Refusing to delete %q: %v.\n", d.Dir.Path(), err)
		return ExitFailed
	}
	say(out, "Wipe will do this, in order:")
	sayf(out, "1. Stop and unload the background agent %s.\n", d.AgentLabel)
	if d.Route.PlanLine != "" {
		sayf(out, "2. %s\n", d.Route.PlanLine)
	}
	sayf(out, "Then delete the data folder %s containing:\n", d.Dir.Path())
	for _, l := range describeDir(d.Dir.Path()) {
		say(out, l)
	}
	sayf(out, "Then delete the agent file %s.\n", d.PlistPath)
	p := newPrompter(d.IO)
	if !p.confirm(WordWipe) {
		say(out, "Cancelled. Nothing was removed.")
		return ExitAborted
	}

	if err := d.Agent.Bootout(); err != nil {
		say(out, "The background agent could not be stopped, so nothing was deleted.")
		return ExitFailed
	}
	code := ExitOK
	if d.Route.BeforeDelete != nil {
		if err := d.Route.BeforeDelete(); err != nil {
			say(out, "The route step failed. Local data will still be deleted.")
			if d.Route.FailureNote != "" {
				say(out, d.Route.FailureNote)
			}
			code = ExitPartial
		}
	}
	if err := os.RemoveAll(d.Dir.Path()); err != nil {
		say(out, "The data folder could not be fully deleted.")
		return ExitFailed
	}
	sayf(out, "Deleted the data folder %s.\n", d.Dir.Path())
	if err := d.Agent.Remove(); err != nil {
		say(out, "The agent file could not be deleted.")
		return ExitFailed
	}
	sayf(out, "Deleted the agent file %s.\n", d.PlistPath)
	for _, n := range d.Route.AfterNotes {
		say(out, n)
	}
	return code
}
