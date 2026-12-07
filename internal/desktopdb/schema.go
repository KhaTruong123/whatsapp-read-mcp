package desktopdb

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
)

// requiredColumns must all exist before anything is copied.
var requiredColumns = map[string][]string{
	"ZWACHATSESSION": {"Z_PK", "ZCONTACTJID", "ZPARTNERNAME", "ZSESSIONTYPE"},
	"ZWAMESSAGE":     {"Z_PK", "ZCHATSESSION", "ZMESSAGEDATE", "ZTEXT", "ZISFROMME"},
}

// Degraded feature names written to meta.source_degraded.
const (
	featureSenderJID   = "sender_jid"
	featureSenderNames = "sender_names"
	featureMsgTypes    = "message_types"
	featureMedia       = "media"
	featureMediaTitles = "media_titles"
)

// schemaInfo is what the check learned about the source.
type schemaInfo struct {
	tables map[string]map[string]bool

	Missing  []string // "TABLE" or "TABLE.COLUMN", required items only
	Degraded []string // feature names

	fromJID, msgType, msgPush bool
	memberNames, memberJID    bool
	profilePush               bool
	media, mediaTitle         bool
}

func (s *schemaInfo) has(table string, cols ...string) bool {
	t, ok := s.tables[table]
	if !ok {
		return false
	}
	for _, c := range cols {
		if !t[c] {
			return false
		}
	}
	return true
}

// readSchema lists the tables and columns of the source, then checks them.
func readSchema(db *sql.DB) (*schemaInfo, error) {
	rows, err := db.QueryContext(context.Background(),
		`SELECT m.name, p.name FROM sqlite_master m, pragma_table_info(m.name) p WHERE m.type = 'table'`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	s := &schemaInfo{tables: map[string]map[string]bool{}}
	for rows.Next() {
		var table, col string
		if err := rows.Scan(&table, &col); err != nil {
			return nil, err
		}
		if s.tables[table] == nil {
			s.tables[table] = map[string]bool{}
		}
		s.tables[table][col] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	s.check()
	return s, nil
}

func (s *schemaInfo) check() {
	for table, cols := range requiredColumns {
		if _, ok := s.tables[table]; !ok {
			s.Missing = append(s.Missing, table)
			continue
		}
		for _, c := range cols {
			if !s.tables[table][c] {
				s.Missing = append(s.Missing, table+"."+c)
			}
		}
	}
	sort.Strings(s.Missing)

	s.fromJID = s.has("ZWAMESSAGE", "ZFROMJID")
	s.msgType = s.has("ZWAMESSAGE", "ZMESSAGETYPE")
	s.msgPush = s.has("ZWAMESSAGE", "ZPUSHNAME")
	member := s.has("ZWAMESSAGE", "ZGROUPMEMBER") && s.has("ZWAGROUPMEMBER", "Z_PK")
	s.memberNames = member && (s.has("ZWAGROUPMEMBER", "ZCONTACTNAME") || s.has("ZWAGROUPMEMBER", "ZFIRSTNAME"))
	s.memberJID = member && s.has("ZWAGROUPMEMBER", "ZMEMBERJID")
	s.profilePush = s.fromJID && s.has("ZWAPROFILEPUSHNAME", "ZJID", "ZPUSHNAME")
	s.media = s.has("ZWAMEDIAITEM", "ZMESSAGE", "ZMEDIALOCALPATH")
	s.mediaTitle = s.media && s.has("ZWAMEDIAITEM", "ZTITLE")

	if !s.fromJID && !s.memberJID {
		s.Degraded = append(s.Degraded, featureSenderJID)
	}
	if !s.memberNames && !s.profilePush && !s.msgPush {
		s.Degraded = append(s.Degraded, featureSenderNames)
	}
	if !s.msgType {
		s.Degraded = append(s.Degraded, featureMsgTypes)
	}
	if !s.media {
		s.Degraded = append(s.Degraded, featureMedia)
	} else if !s.mediaTitle {
		s.Degraded = append(s.Degraded, featureMediaTitles)
	}
}

// namesJSON renders the table and column names, never any value, for
// meta.source_schema.
func (s *schemaInfo) namesJSON() string {
	out := map[string][]string{}
	for t, cols := range s.tables {
		for c := range cols {
			out[t] = append(out[t], c)
		}
		sort.Strings(out[t])
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return fmt.Sprintf("%d tables", len(out))
	}
	return string(raw)
}
