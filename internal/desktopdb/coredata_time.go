// Package desktopdb reads the official WhatsApp Desktop database, strictly
// read-only, and copies allowlisted chats into the private message store. It
// has no network code and no WhatsApp protocol library.
package desktopdb

import "math"

// coreDataEpochOffset is the number of seconds between 1970-01-01 and the
// Core Data epoch, 2001-01-01, both UTC.
const coreDataEpochOffset = 978307200

// CoreDataToUnixMilli converts a Core Data timestamp (seconds since
// 2001-01-01 UTC) to Unix milliseconds, rounded to the nearest millisecond.
func CoreDataToUnixMilli(seconds float64) int64 {
	return int64(math.Round((seconds + coreDataEpochOffset) * 1000))
}

// UnixMilliToCoreData converts Unix milliseconds to a Core Data timestamp.
func UnixMilliToCoreData(ms int64) float64 {
	return float64(ms)/1000 - coreDataEpochOffset
}
