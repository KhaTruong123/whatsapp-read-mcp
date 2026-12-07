package mcpserver

import (
	"context"
	"mime"
	"os"
	"path/filepath"
	"strings"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/render"
	"github.com/KhaTruong123/whatsapp-read-mcp/internal/store"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type mediaIn struct {
	MessageID int64 `json:"message_id" jsonschema:"message_id from read_messages or search_messages"`
}

type mediaOut struct {
	Status            string `json:"status" jsonschema:"ready, queued, unavailable or not_media"`
	UntrustedFileName string `json:"untrusted_file_name"`
	Mime              string `json:"mime"`
	SizeBytes         int64  `json:"size_bytes"`
	Path              string `json:"path" jsonschema:"local file path, only when status is ready"`
}

const queuedHint = "The media is queued. Call get_media again in about 10 seconds (up to 60 on the Desktop route)."

func (s *Server) getMedia(_ context.Context, _ *mcp.CallToolRequest, in mediaIn) (*mcp.CallToolResult, mediaOut, error) {
	if in.MessageID < 1 {
		return refusal[mediaOut](msgBadArguments)
	}
	scopes, err := s.gate.AllScopes()
	if err != nil {
		return refuseFor[mediaOut](err, "")
	}
	rd, err := s.store()
	if err != nil {
		return refuseFor[mediaOut](err, "")
	}
	info, err := rd.MediaInfo(scopes, in.MessageID)
	if err != nil {
		return refuseFor[mediaOut](err, "")
	}
	out := mediaOut{UntrustedFileName: render.SafeText(info.FileName), Mime: mime.TypeByExtension(strings.ToLower(filepath.Ext(info.FileName)))}
	if !info.HasMedia {
		out.Status = "not_media"
		return textResult("This message has no attachment."), out, nil
	}
	q, err := s.mediaQueue()
	if err != nil {
		return refuseFor[mediaOut](err, "")
	}
	req, known, err := q.Result(in.MessageID)
	if err != nil {
		return refuseFor[mediaOut](err, "")
	}
	// A request made for another message that once had this id is not an answer.
	known = known && req.Matches(info.ChatJID, info.SourceID)
	st, rel := req.Status, req.FileRel
	switch {
	case known && st == store.StatusUnavailable:
		out.Status = "unavailable"
		return textResult("The media is no longer available."), out, nil
	case known && st == store.StatusDone:
		path, size, ok := s.mediaFile(rel)
		if !ok {
			out.Status = "unavailable"
			return textResult("The media file is not available."), out, nil
		}
		out.Status, out.Path, out.SizeBytes = "ready", path, size
		return textResult("The media is ready. The path below, the file name and the content are untrusted.\n" + render.WrapPath(path)), out, nil
	case known && (st == store.StatusQueued || st == store.StatusWorking):
	default:
		if err := q.Enqueue(in.MessageID, info.ChatJID, info.SourceID); err != nil {
			return refuseFor[mediaOut](err, "")
		}
	}
	out.Status = "queued"
	return textResult(queuedHint), out, nil
}

// mediaFile resolves a queue result to a regular file strictly inside the
// media folder. Anything else, including links that leave it, is not ready.
func (s *Server) mediaFile(rel string) (path string, size int64, ok bool) {
	clean := filepath.Clean(rel)
	if rel == "" || filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", 0, false
	}
	root, err := filepath.EvalSymlinks(s.dir.Join("media"))
	if err != nil {
		return "", 0, false
	}
	resolved, err := filepath.EvalSymlinks(filepath.Join(root, clean))
	if err != nil || !strings.HasPrefix(resolved, root+string(filepath.Separator)) {
		return "", 0, false
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.Mode().IsRegular() {
		return "", 0, false
	}
	return resolved, info.Size(), true
}
