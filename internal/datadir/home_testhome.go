//go:build testhome

package datadir

import "os"

func init() {
	homeOverride = func() (string, bool) {
		h := os.Getenv(TestHomeEnv)
		return h, h != ""
	}
}
