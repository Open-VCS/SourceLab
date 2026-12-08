package repoapi

import (
	"bytes"
	"errors"
	"strings"
	"unicode/utf8"
)

const (
	suggestionFileLimit = 256 << 10
	suggestionTextLimit = 16 << 10
)

// Replace an inclusive, one-based source-side range. A blank replacement
// deletes those lines; other bytes outside the range must remain identical.
func replaceSuggestion(old []byte, start, end int, replacement string) ([]byte, error) {
	if !utf8.Valid(old) || !utf8.ValidString(replacement) || bytes.IndexByte(old, 0) >= 0 ||
		len(old) > suggestionFileLimit || len(replacement) > suggestionTextLimit ||
		strings.ContainsAny(replacement, "\x00\r") || start < 1 || end < start || end-start >= 200 {
		return nil, errors.New("the suggestion is not compatible with this text file")
	}
	lines := bytes.SplitAfter(old, []byte{'\n'})
	if len(lines[len(lines)-1]) == 0 {
		lines = lines[:len(lines)-1]
	}
	if end > len(lines) {
		return nil, errors.New("the selected source-side lines no longer exist")
	}
	newline := "\n"
	if bytes.Contains(old, []byte("\r\n")) {
		newline = "\r\n"
	}
	for _, line := range lines {
		body := bytes.TrimSuffix(line, []byte(newline))
		if bytes.ContainsAny(body, "\r\n") {
			return nil, errors.New("suggestions require consistent line endings")
		}
	}
	var out bytes.Buffer
	for _, line := range lines[:start-1] {
		out.Write(line)
	}
	if replacement != "" {
		out.WriteString(strings.ReplaceAll(replacement, "\n", newline))
		if bytes.HasSuffix(lines[end-1], []byte(newline)) {
			out.WriteString(newline)
		}
	}
	for _, line := range lines[end:] {
		out.Write(line)
	}
	if bytes.Equal(old, out.Bytes()) {
		return nil, errors.New("the suggestion does not change the file")
	}
	return out.Bytes(), nil
}
