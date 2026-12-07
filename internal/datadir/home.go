package datadir

import (
	"errors"
	"os/user"
	"path/filepath"
)

// TestHomeEnv names the variable that moves the home folder in a binary built
// with the testhome tag. Builds without that tag never read it.
const TestHomeEnv = "WA_MCP_TEST_HOME"

// homeOverride is set only in a testhome build.
var homeOverride func() (string, bool)

// Home returns the home folder from the account record, never from $HOME. A
// process of the same user can set the environment of a launchd job, and the
// helper holds Full Disk Access, so the environment must not choose where it
// reads or writes.
func Home() (string, error) {
	if homeOverride != nil {
		if h, ok := homeOverride(); ok {
			return h, nil
		}
	}
	u, err := user.Current()
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(u.HomeDir) {
		return "", errors.New("datadir: the account has no absolute home folder")
	}
	return u.HomeDir, nil
}
