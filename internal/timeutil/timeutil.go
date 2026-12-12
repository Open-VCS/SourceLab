// Package timeutil provides the timestamp rendering shared by the persistence
// and API layers.
package timeutil

import "time"

// FormatTimestamp renders t in the canonical UTC RFC 3339 nanosecond form used
// for API payloads and stored text timestamps.
func FormatTimestamp(t time.Time) string {
	return t.UTC().Format(time.RFC3339Nano)
}
