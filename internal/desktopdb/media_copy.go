package desktopdb

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/datadir"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/logx"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/store"
)

// DefaultMaxMediaBytes caps one copied file.
const DefaultMaxMediaBytes int64 = 100 * 1024 * 1024

const (
	maxClaimsPerRun = 100
	maxNameLen      = 80
)

// Error codes stored with a request that did not finish.
const (
	codeUnavailable = "media_unavailable"
	codeTooLarge    = "media_too_large"
	codeCopyFailed  = "media_copy_failed"
	codeChanged     = "message_changed"
)

var (
	errMediaUnavailable = errors.New("media not available")
	errMediaTooLarge    = errors.New("media too large")
)

// schemaRoot is the folder media references resolve under.
func schemaRoot(cfg Config) string { return filepath.Join(cfg.Container, "Message") }

// serveMedia finishes every queued request it can claim. For each one it
// checks the chat and source id of the claimed request against the message
// before copying, and finishes the request only while it still names the same
// message.
func serveMedia(cfg Config, data *datadir.Root, w *store.Writer, q *store.Queue, root string) (done, failed int, err error) {
	limit := cfg.MaxMediaBytes
	if limit <= 0 {
		limit = DefaultMaxMediaBytes
	}
	// The reader shares the writer's checked file; opening messages.db by name
	// again would follow a link planted since the writer opened it.
	reader, err := w.OpenReader()
	if err != nil {
		return 0, 0, err
	}
	defer func() { _ = reader.Close() }()
	// The media folder is opened once, on first use, and every write goes
	// through that handle. Swapping the folder for a link afterwards cannot
	// redirect a copy.
	var media *datadir.Root
	defer func() {
		if media != nil {
			_ = media.Close()
		}
	}()
	openMedia := func() (*datadir.Root, error) {
		if media != nil {
			return media, nil
		}
		m, err := data.OpenSubdir("media", true)
		if err != nil {
			return nil, err
		}
		media = m
		return m, nil
	}

	for i := 0; i < maxClaimsPerRun; i++ {
		c, ok, err := q.Claim()
		if err != nil {
			return done, failed, err
		}
		if !ok {
			break
		}
		st, rel, code := serveOne(cfg, w, reader, c, root, openMedia, limit)
		if _, err := q.Finish(c, st, rel, code); err != nil {
			return done, failed, err
		}
		if st == store.StatusDone {
			done++
		} else {
			failed++
		}
		cfg.Log.Event(logx.EventMediaCopy, logx.Count(logx.KeyCopied, btoi(st == store.StatusDone)))
	}
	return done, failed, nil
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// serveOne returns the final status, the file name inside the media folder and
// an error code for one claimed request.
func serveOne(cfg Config, w *store.Writer, rd *store.Reader, c store.Claimed, root string, openMedia func() (*datadir.Root, error), limit int64) (store.Status, string, string) {
	scopes, err := cfg.Gate.AllScopes()
	if err != nil {
		return store.StatusFailed, "", codeUnavailable
	}
	info, err := rd.MediaInfo(scopes, c.MessageID)
	if err != nil {
		return store.StatusUnavailable, "", codeUnavailable
	}
	if info.ChatJID != c.ChatJID || info.SourceID != c.SourceID {
		return store.StatusUnavailable, "", codeChanged
	}
	if !info.HasMedia {
		return store.StatusUnavailable, "", codeUnavailable
	}
	chat, source, ref, err := w.MediaRef(c.MessageID)
	if err != nil || chat != c.ChatJID || source != c.SourceID {
		return store.StatusUnavailable, "", codeChanged
	}
	rel, err := copyMedia(root, openMedia, c.MessageID, info.FileName, ref, limit)
	switch {
	case err == nil:
		return store.StatusDone, rel, ""
	case errors.Is(err, errMediaUnavailable):
		return store.StatusUnavailable, "", codeUnavailable
	case errors.Is(err, errMediaTooLarge):
		return store.StatusFailed, "", codeTooLarge
	}
	return store.StatusFailed, "", codeCopyFailed
}

// resolveMedia turns a reference into a regular file that sits inside root
// after every link is followed.
func resolveMedia(root, ref string) (string, error) {
	if ref == "" || filepath.IsAbs(ref) || strings.ContainsFunc(ref, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return "", errMediaUnavailable
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", errMediaUnavailable
	}
	// The Message folder itself must not be a link: the containment check below
	// would otherwise be made against wherever the link points.
	realParent, err := filepath.EvalSymlinks(filepath.Dir(root))
	if err != nil || realRoot != filepath.Join(realParent, filepath.Base(root)) {
		return "", errMediaUnavailable
	}
	resolved, err := filepath.EvalSymlinks(filepath.Join(realRoot, ref))
	if err != nil || !strings.HasPrefix(resolved, realRoot+string(filepath.Separator)) {
		return "", errMediaUnavailable
	}
	return resolved, nil
}

// copyMedia copies the file behind ref into the media folder as <id>-<safe name> with
// mode 0600 and returns that name.
func copyMedia(root string, openMedia func() (*datadir.Root, error), id int64, title, ref string, limit int64) (string, error) {
	path, err := resolveMedia(root, ref)
	if err != nil {
		return "", err
	}
	in, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0) // #nosec G304 -- path was resolved and checked to stay inside the group container
	if err != nil {
		return "", errMediaUnavailable
	}
	defer func() { _ = in.Close() }()
	info, err := in.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return "", errMediaUnavailable
	}
	if info.Size() > limit {
		return "", errMediaTooLarge
	}
	mediaDir, err := openMedia()
	if err != nil {
		return "", err
	}
	afterMediaDirOpen()
	name := strconv.FormatInt(id, 10) + "-" + safeFileName(title, ref)
	part := "." + name + ".part"
	_ = mediaDir.Raw().Remove(part)
	out, err := mediaDir.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_EXCL)
	if err != nil {
		return "", err
	}
	n, err := io.Copy(out, io.LimitReader(in, limit+1))
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > limit {
		err = errMediaTooLarge
	}
	if err != nil {
		_ = mediaDir.Raw().Remove(part)
		return "", err
	}
	if err := mediaDir.Raw().Rename(part, name); err != nil {
		_ = mediaDir.Raw().Remove(part)
		return "", err
	}
	return name, nil
}

// safeFileName keeps only [A-Za-z0-9._-] from the sender's file name, drops
// any folder part and leading dots, and caps the length. The original name
// stays in messages.db.
func safeFileName(title, ref string) string {
	base := baseName(title)
	if base == "" {
		base = baseName(ref)
	}
	var b strings.Builder
	for _, r := range base {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	name := strings.TrimLeft(b.String(), ".")
	if len(name) > maxNameLen {
		ext := filepath.Ext(name)
		if len(ext) > 10 {
			ext = ""
		}
		name = name[:maxNameLen-len(ext)] + ext
	}
	if name == "" {
		return "file"
	}
	return name
}

// beforeSweepDelete is a test seam between listing and deleting.
var beforeSweepDelete = func() {}

// afterMediaDirOpen is a test seam between opening the media folder and writing into it.
var afterMediaDirOpen = func() {}

var mediaNamePattern = regexp.MustCompile(`^([0-9]+)-[A-Za-z0-9._-]+$`)

// sweepMedia removes every entry of the media folder that does not belong to
// a message of an allowlisted chat: files of removed chats, files with an
// unexpected name and half-written copies. A missing folder is fine.
//
// The folder is opened once as an os.Root and every delete goes through that
// handle, so swapping the folder for a link after it was opened cannot point a
// delete anywhere else.
func sweepMedia(data *datadir.Root, allowedIDs map[int64]struct{}) error {
	info, err := data.Raw().Lstat("media")
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		// A link or a file where the folder belongs: drop only that entry and
		// never read through it.
		if err := data.Raw().Remove("media"); err != nil {
			return fmt.Errorf("remove media path that is not a folder: %w", err)
		}
		return nil
	}
	// OpenSubdir checks that the opened folder is the one just inspected, so a
	// swap for a link in between is refused.
	media, err := data.OpenSubdir("media", false)
	if err != nil {
		return err
	}
	defer func() { _ = media.Close() }()
	root := media.Raw()
	d, err := root.Open(".")
	if err != nil {
		return err
	}
	entries, err := d.ReadDir(-1)
	_ = d.Close()
	if err != nil {
		return err
	}
	beforeSweepDelete()
	for _, e := range entries {
		keep := false
		if m := mediaNamePattern.FindStringSubmatch(e.Name()); m != nil && e.Type().IsRegular() {
			if id, perr := strconv.ParseInt(m[1], 10, 64); perr == nil {
				_, keep = allowedIDs[id]
			}
		}
		if keep {
			continue
		}
		// Root.RemoveAll unlinks a link entry itself and never leaves the root.
		if err := root.RemoveAll(e.Name()); err != nil {
			return fmt.Errorf("remove stray media entry: %w", err)
		}
	}
	return nil
}
