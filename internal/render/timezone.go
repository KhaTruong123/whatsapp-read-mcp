package render

import (
	"time"
	// Embedded zone data, so Asia/Ho_Chi_Minh resolves on a Mac without system zoneinfo.
	_ "time/tzdata"
)

var saigon = mustLocation("Asia/Ho_Chi_Minh")

func mustLocation(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic("render: time zone " + name + " unavailable: " + err.Error())
	}
	return loc
}

// Time formats Unix milliseconds as RFC 3339 in Saigon time (+07:00).
func Time(unixMillis int64) string {
	return time.UnixMilli(unixMillis).In(saigon).Format(time.RFC3339)
}
