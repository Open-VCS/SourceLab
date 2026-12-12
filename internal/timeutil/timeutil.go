// Package timeutil provides the timestamp rendering shared by the persistence
// and API layers.
package timeutil

import "time"

// FormatTimestamp renders t in the canonical UTC RFC 3339 nanosecond form used
// for API payloads and stored text timestamps.
func FormatTimestamp(t time.Time) string {
	return t.UTC().Format(time.RFC3339Nano)
}

// ParseFirst parses value using the first layout that accepts it, preserving
// the caller's layout order and precedence. It reports false when no layout
// matches. The caller owns trimming, zone normalisation and error wording.
func ParseFirst(value string, layouts []string) (time.Time, bool) {
	for _, layout := range layouts {
		parsed, err := time.Parse(layout, value)
		if err == nil {
			return parsed, true
		}
	}
	return time.Time{}, false
}
