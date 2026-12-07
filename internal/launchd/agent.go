package launchd

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/datadir"
)

// Launchctl is the part of launchctl this program uses. Tests replace it.
type Launchctl interface {
	Bootstrap(domain, plistPath string) error
	Bootout(target string) error
	IsLoaded(target string) (bool, error)
}

// SystemLaunchctl runs /bin/launchctl.
type SystemLaunchctl struct{}

func run(args ...string) error {
	return exec.Command("/bin/launchctl", args...).Run() // #nosec G204 -- fixed binary; arguments are built from the label constants, the uid and our own plist path
}

// Bootstrap loads the plist into the domain.
func (SystemLaunchctl) Bootstrap(domain, plistPath string) error {
	return run("bootstrap", domain, plistPath)
}

// Bootout unloads the service target.
func (SystemLaunchctl) Bootout(target string) error { return run("bootout", target) }

// IsLoaded reports whether launchd knows the service target.
func (SystemLaunchctl) IsLoaded(target string) (bool, error) {
	err := run("print", target)
	if err == nil {
		return true, nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return false, nil
	}
	return false, err
}

// Agent is one installed (or installable) LaunchAgent.
type Agent struct {
	Label     string
	AgentsDir string // ~/Library/LaunchAgents in production
	UID       int
	Ctl       Launchctl
}

// NewAgent builds the agent of a route for the current user.
func NewAgent(route Route, ctl Launchctl) (*Agent, error) {
	label, err := Spec{Route: route}.Label()
	if err != nil {
		return nil, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("find home directory: %w", err)
	}
	return &Agent{Label: label, AgentsDir: filepath.Join(home, "Library", "LaunchAgents"), UID: os.Getuid(), Ctl: ctl}, nil
}

// PlistPath is the plist file of the agent.
func (a *Agent) PlistPath() string { return filepath.Join(a.AgentsDir, a.Label+".plist") }

func (a *Agent) domain() string { return "gui/" + strconv.Itoa(a.UID) }
func (a *Agent) target() string { return a.domain() + "/" + a.Label }

// IsLoaded reports whether launchd has the agent loaded.
func (a *Agent) IsLoaded() (bool, error) { return a.Ctl.IsLoaded(a.target()) }

// Install writes the plist (mode 0644, launchd refuses group-writable files)
// and loads it. An agent that is already loaded is unloaded first.
func (a *Agent) Install(s Spec) error {
	label, err := s.Label()
	if err != nil {
		return err
	}
	if label != a.Label {
		return errors.New("launchd: spec route does not match the agent")
	}
	raw, err := Render(s)
	if err != nil {
		return err
	}
	if err := datadir.At(s.DataDir).Ensure(); err != nil {
		return err
	}
	if err := os.MkdirAll(a.AgentsDir, 0o755); err != nil { // #nosec G301 -- ~/Library/LaunchAgents is a standard 0755 folder
		return fmt.Errorf("create LaunchAgents folder: %w", err)
	}
	if err := writeAtomic(a.PlistPath(), raw); err != nil {
		return err
	}
	if err := a.Bootout(); err != nil {
		return err
	}
	if err := a.Ctl.Bootstrap(a.domain(), a.PlistPath()); err != nil {
		return fmt.Errorf("launchctl bootstrap failed: %w", err)
	}
	return nil
}

// Bootout unloads the agent. An agent that is not loaded is not an error.
func (a *Agent) Bootout() error {
	loaded, err := a.Ctl.IsLoaded(a.target())
	if err != nil {
		return fmt.Errorf("launchctl print failed: %w", err)
	}
	if !loaded {
		return nil
	}
	if err := a.Ctl.Bootout(a.target()); err != nil {
		return fmt.Errorf("launchctl bootout failed: %w", err)
	}
	return nil
}

// Remove deletes the plist; a missing file is not an error.
func (a *Agent) Remove() error {
	if err := os.Remove(a.PlistPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove plist: %w", err)
	}
	return nil
}

// Uninstall unloads the agent and deletes its plist.
func (a *Agent) Uninstall() error {
	if err := a.Bootout(); err != nil {
		return err
	}
	return a.Remove()
}

func writeAtomic(path string, raw []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".plist-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp plist: %w", err)
	}
	name := tmp.Name()
	fail := func(err error) error { _ = tmp.Close(); _ = os.Remove(name); return err }
	if err := tmp.Chmod(0o644); err != nil { // #nosec G302 -- launchd needs a readable, not group-writable plist
		return fail(fmt.Errorf("set plist mode: %w", err))
	}
	if _, err := tmp.Write(raw); err != nil {
		return fail(fmt.Errorf("write plist: %w", err))
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return fmt.Errorf("close plist: %w", err)
	}
	if err := os.Rename(name, path); err != nil {
		_ = os.Remove(name)
		return fmt.Errorf("replace plist: %w", err)
	}
	return nil
}
