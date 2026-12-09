// Command wa-desktop-sync copies allowlisted chats from WhatsApp Desktop's
// own database into this tool's private folder. launchd runs "sync" in the
// background; the other subcommands are for the person at a terminal.
//
// Only "sync" and "allow add" open the Desktop database, and both open it
// read-only in place. "allow add" searches chat names there at the moment you
// ask and stores only the chat you pick. Every other subcommand works from the
// private folder alone: status reads what the last sync recorded.
package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/admin"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/datadir"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/desktopdb"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/launchd"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/store"
)

// Exit codes beyond the shared admin codes.
const exitUsage = 2

const usage = `Usage: wa-desktop-sync <command>

  sync                       one sync run (launchd runs this)
  install [--print-plist]    set up the data folder and the background job
  uninstall                  stop the background job and delete its plist; data stays
  allow add <words>          allow a chat found by name (Terminal only)
  allow remove <words>       stop allowing a chat (Terminal only)
  allow list                 show the allowed chats
  status [--schema]          show state; --schema lists the source table and column names
  wipe                       delete all data and the background job (Terminal only)
`

// helperEnv is everything the subcommands touch outside their own code.
// Tests replace it; production builds it in systemEnv.
type helperEnv struct {
	IO  admin.IO
	Err io.Writer
	Dir datadir.Dir
	// Agent is the launchd job of this helper.
	Agent *launchd.Agent
	// Binary is the absolute path launchd is told to run.
	Binary string
	// SourcePath is the Desktop app's ChatStorage.sqlite; Container is its group container.
	SourcePath string
	Container  string
	Zone       *time.Location
	Now        func() time.Time
	// PeakRSSKB returns the process's peak resident memory in kilobytes.
	PeakRSSKB func() int64
}

// say, sayln and sayf write to a terminal or log; a broken stream is not worth failing over.
func say(w io.Writer, s string) { _, _ = fmt.Fprint(w, s) }

func sayln(w io.Writer, s string) { _, _ = fmt.Fprintln(w, s) }

func sayf(w io.Writer, format string, a ...any) { _, _ = fmt.Fprintf(w, format, a...) }

func main() { os.Exit(run(os.Args[1:], systemEnv())) }

func systemEnv() helperEnv {
	home, herr := datadir.Home()
	dir, derr := datadir.Default()
	agent, aerr := launchd.NewAgent(launchd.RouteDesktopSync, launchd.SystemLaunchctl{})
	bin, berr := os.Executable()
	if berr == nil {
		bin, berr = filepath.EvalSymlinks(bin)
	}
	if herr != nil || derr != nil || aerr != nil || berr != nil {
		sayln(os.Stderr, "wa-desktop-sync: cannot find the home folder or this program's path")
		os.Exit(admin.ExitFailed)
	}
	container := filepath.Join(home, "Library", "Group Containers", "group.net.whatsapp.WhatsApp.shared")
	return helperEnv{
		IO: admin.SystemIO(), Err: os.Stderr, Dir: dir, Agent: agent, Binary: bin,
		SourcePath: filepath.Join(container, "ChatStorage.sqlite"), Container: container,
		Zone: time.Local, Now: time.Now, PeakRSSKB: peakRSSKB,
	}
}

// peakRSSKB reads the process's peak resident memory. macOS reports bytes.
func peakRSSKB() int64 {
	var ru syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &ru); err != nil {
		return 0
	}
	return int64(ru.Maxrss) / 1024
}

func run(args []string, e helperEnv) int {
	if len(args) == 0 {
		say(e.Err, usage)
		return exitUsage
	}
	rest := args[1:]
	switch args[0] {
	case "sync":
		return syncCmd(e)
	case "install":
		return installCmd(e, rest)
	case "uninstall":
		return uninstallCmd(e)
	case "allow":
		return allowCmd(e, rest)
	case "status":
		return statusCmd(e, rest)
	case "wipe":
		return wipeCmd(e)
	}
	say(e.Err, usage)
	return exitUsage
}

func allowCmd(e helperEnv, args []string) int {
	d := admin.AllowDeps{
		IO:            e.IO,
		AllowlistPath: e.Dir.AllowlistFile(),
		FindChats: func(words string, limit int) ([]store.CatalogEntry, error) {
			found, err := desktopdb.SearchChats(e.SourcePath, words, limit)
			if err != nil {
				return nil, &admin.FindError{State: desktopdb.StateOf(err)}
			}
			return found, nil
		},
		Now:  e.Now,
		Zone: e.Zone,
	}
	if len(args) == 0 {
		say(e.Err, usage)
		return exitUsage
	}
	words := strings.Join(args[1:], " ")
	switch args[0] {
	case "add":
		return admin.AllowAdd(d, words)
	case "remove":
		return admin.AllowRemove(d, words)
	case "list":
		return admin.AllowList(d)
	}
	say(e.Err, usage)
	return exitUsage
}
