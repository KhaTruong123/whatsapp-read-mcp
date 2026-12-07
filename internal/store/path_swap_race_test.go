package store_test

import (
	"flag"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/datadir"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/store"
)

var pathRaceSoak = flag.Bool("path-race-soak", false, "run the database name swap race for many more opens")

// An attacker that cannot read the protected folder swaps the database name in
// the data folder with a link to a protected database, as fast as it can,
// while the store opens and writes in a loop. No open may ever write into the
// protected database.
func TestDatabaseNameSwappedForLinkNeverWritesLinkTarget(t *testing.T) {
	runs, budget := 2000, 90*time.Second
	if *pathRaceSoak {
		runs, budget = 50000, 20*time.Minute
	}
	cases := map[string]func(root *datadir.Root, i int) (opened, wrote bool){
		"messages.db": func(root *datadir.Root, i int) (bool, bool) {
			w, err := store.OpenWriterIn(root, "messages.db", nil)
			if err != nil {
				return false, false
			}
			defer func() { _ = w.Close() }()
			return true, w.UpsertChat(store.Chat{JID: "a@g.us", Name: "run", Kind: "group", LastMessageAt: int64(i)}) == nil
		},
		"media-queue.db": func(root *datadir.Root, i int) (bool, bool) {
			q, err := store.OpenQueueIn(root, "media-queue.db", nil)
			if err != nil {
				return false, false
			}
			defer func() { _ = q.Close() }()
			return true, q.Enqueue(int64(i%store.MaxPendingMedia), "a@g.us", "s") == nil
		},
	}
	for name, openAndWrite := range cases {
		t.Run(name, func(t *testing.T) {
			data := t.TempDir()
			target := newProtectedDB(t)
			first, err := datadir.OpenRootAt(data)
			if err != nil {
				t.Fatal(err)
			}
			if opened, _ := openAndWrite(first, 0); !opened {
				t.Fatal("the first open, before any attack, failed")
			}
			_ = first.Close()
			if err := os.Symlink(target.path, filepath.Join(data, "decoy")); err != nil {
				t.Fatal(err)
			}

			stop := make(chan struct{})
			var wg sync.WaitGroup
			wg.Add(1)
			swaps := 0
			go func() {
				defer wg.Done()
				for {
					select {
					case <-stop:
						return
					default:
					}
					if unix.RenamexNp(filepath.Join(data, name), filepath.Join(data, "decoy"), unix.RENAME_SWAP) == nil {
						swaps++
					}
				}
			}()

			wins, refused, written, done := 0, 0, 0, 0
			deadline := time.Now().Add(budget)
			for i := 1; i <= runs && time.Now().Before(deadline); i++ {
				done++
				root, err := datadir.OpenRootAt(data)
				if err != nil {
					refused++
					continue
				}
				opened, wrote := openAndWrite(root, i)
				_ = root.Close()
				switch {
				case !opened:
					refused++
				case wrote:
					written++
				}
				if target.changed(t) {
					wins++
					break
				}
			}
			close(stop)
			wg.Wait()
			t.Logf("%s: runs=%d swaps=%d written=%d refused=%d target_changed=%d", name, done, swaps, written, refused, wins)
			if wins != 0 {
				t.Fatalf("an open wrote into the protected database through the swapped name")
			}
			target.check(t)
			if done < runs && !*pathRaceSoak {
				t.Fatalf("only %d of %d runs finished in %v", done, runs, budget)
			}
		})
	}
}
