package desktopdb

import (
	"context"
	"strconv"
	"strings"

	"github.com/KhaTruong123/whatsapp-read-mcp/internal/store"
)

const pageSize = 500

// Message type codes of the source. The code table is not documented; codes
// that are not listed become "other", and a media row marks has_media either way.
var messageKinds = map[int64]string{
	0: "text", 1: "image", 2: "video", 3: "audio", 5: "location",
	7: "link", 8: "document", 11: "video", 15: "sticker",
}

var mediaKinds = map[string]bool{"image": true, "video": true, "audio": true, "document": true, "sticker": true}

// messageSelect builds the page query from the columns the source has. A
// missing optional column becomes an empty constant.
func messageSelect(s *schemaInfo) string {
	senderJID := []string{}
	if s.fromJID {
		senderJID = append(senderJID, `NULLIF(m.ZFROMJID,'')`)
	}
	if s.memberJID {
		senderJID = append(senderJID, `NULLIF((SELECT g.ZMEMBERJID FROM ZWAGROUPMEMBER g WHERE g.Z_PK = m.ZGROUPMEMBER),'')`)
	}
	var names []string
	if s.memberNames {
		if s.has("ZWAGROUPMEMBER", "ZCONTACTNAME") {
			names = append(names, `NULLIF((SELECT g.ZCONTACTNAME FROM ZWAGROUPMEMBER g WHERE g.Z_PK = m.ZGROUPMEMBER),'')`)
		}
		if s.has("ZWAGROUPMEMBER", "ZFIRSTNAME") {
			names = append(names, `NULLIF((SELECT g.ZFIRSTNAME FROM ZWAGROUPMEMBER g WHERE g.Z_PK = m.ZGROUPMEMBER),'')`)
		}
	}
	if s.profilePush {
		names = append(names, `NULLIF((SELECT p.ZPUSHNAME FROM ZWAPROFILEPUSHNAME p WHERE p.ZJID = m.ZFROMJID LIMIT 1),'')`)
	}
	if s.msgPush {
		names = append(names, `NULLIF(m.ZPUSHNAME,'')`)
	}
	coalesce := func(parts []string) string {
		if len(parts) == 0 {
			return `''`
		}
		return "COALESCE(" + strings.Join(append(parts, `''`), ", ") + ")"
	}
	msgType, title, path, mediaRows := `-1`, `''`, `''`, `0`
	if s.msgType {
		msgType = `COALESCE(m.ZMESSAGETYPE,-1)`
	}
	if s.media {
		path = `COALESCE((SELECT mi.ZMEDIALOCALPATH FROM ZWAMEDIAITEM mi WHERE mi.ZMESSAGE = m.Z_PK ORDER BY mi.Z_PK LIMIT 1),'')`
		mediaRows = `(SELECT count(*) FROM ZWAMEDIAITEM mi WHERE mi.ZMESSAGE = m.Z_PK)`
		if s.mediaTitle {
			title = `COALESCE((SELECT mi.ZTITLE FROM ZWAMEDIAITEM mi WHERE mi.ZMESSAGE = m.Z_PK ORDER BY mi.Z_PK LIMIT 1),'')`
		}
	}
	return `SELECT m.Z_PK, COALESCE(m.ZMESSAGEDATE,0), COALESCE(m.ZTEXT,''), COALESCE(m.ZISFROMME,0), ` +
		coalesce(senderJID) + `, ` + coalesce(names) + `, ` + msgType + `, ` + title + `, ` + path + `, ` + mediaRows +
		` FROM ZWAMESSAGE m WHERE m.ZCHATSESSION = ? AND m.Z_PK > ? AND (m.Z_PK > ? OR m.ZMESSAGEDATE >= ?)` +
		` ORDER BY m.Z_PK LIMIT ` + strconv.Itoa(pageSize)
}

// readPage returns up to pageSize messages of one chat after the cursor that
// are newer than the watermark or inside the re-read window, and the highest
// Z_PK it saw.
func (s *sourceDB) readPage(query string, chatPK, cursor, watermark int64, cutoff float64, jid string) (recs []store.Record, last int64, err error) {
	rows, err := s.db.QueryContext(context.Background(), query, chatPK, cursor, watermark, cutoff)
	if err != nil {
		return nil, 0, classifyQuery(err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var pk, mtype, fromMe, mediaRows int64
		var date float64
		var text, sender, name, title, path string
		if err := rows.Scan(&pk, &date, &text, &fromMe, &sender, &name, &mtype, &title, &path, &mediaRows); err != nil {
			return nil, 0, classifyQuery(err)
		}
		last = pk
		kind, ok := messageKinds[mtype]
		if !ok {
			kind = "other"
		}
		hasMedia := mediaRows > 0 || mediaKinds[kind]
		fileName := title
		if fileName == "" && path != "" {
			fileName = baseName(path)
		}
		recs = append(recs, store.Record{
			ChatJID: jid, SourceID: strconv.FormatInt(pk, 10), SenderJID: sender, SenderName: name,
			FromMe: fromMe != 0, SentAt: CoreDataToUnixMilli(date), Kind: kind, Text: text,
			FileName: fileName, HasMedia: hasMedia, MediaRef: path,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, 0, classifyQuery(err)
	}
	return recs, last, nil
}

func baseName(p string) string {
	if i := strings.LastIndexAny(p, `/\`); i >= 0 {
		return p[i+1:]
	}
	return p
}
