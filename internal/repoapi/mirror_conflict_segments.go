package repoapi

import (
	"strings"
	"unicode/utf8"
)

const maxEditorBytes = 256 << 10
const maxNativeHunks = 512
const maxNativeMarkedBytes = 3*maxEditorBytes + maxNativeHunks*64

// Empty alternatives (e.g. a deleted line) are data, not missing JSON keys.
type mirrorEditorSegment struct {
	Kind   string  `json:"kind"`
	Text   *string `json:"text,omitempty"`
	Source *string `json:"source,omitempty"`
	Target *string `json:"target,omitempty"`
}

const (
	nativeOurs     = "<<<<<<< source@"
	nativeAncestor = "||||||| base@"
	nativeSplit    = "======="
	nativeTheirs   = ">>>>>>> target@"
)

// file diff's native labels use the revision number and no other text.
func nativeMarkerKind(line string) string {
	if line == nativeSplit {
		return nativeSplit
	}
	for _, prefix := range []string{nativeOurs, nativeAncestor, nativeTheirs} {
		n, ok := strings.CutPrefix(line, prefix)
		if !ok || n == "" {
			continue
		}
		if strings.Trim(n, "0123456789") == "" {
			return prefix
		}
	}
	return ""
}

// Stock Lore 0.16 uses these exact diff3 control lines. Reject a literal
// control line in any parent/ancestor (including an unterminated one) rather
// than confusing repository data with merge structure. Ordinary marker-like
// prose and code are preserved.
func hasNativeMarker(s string) bool {
	for line := range strings.SplitSeq(s, "\n") {
		if nativeMarkerKind(strings.TrimSuffix(line, "\r")) != "" {
			return true
		}
	}
	return false
}

type pinnedLines struct {
	text     string
	consumed int
}

func (p *pinnedLines) match(s string) (string, bool) {
	if s == "" {
		return "", true
	}
	if !strings.HasSuffix(s, "\n") {
		return "", false
	}
	// Native Lore inserts a newline before its next marker if the last
	// alternative ends at an unterminated EOF. Rebind complete lines to their
	// immutable side: never include a synthetic LF in a saved resolution.
	pos := -1
	if strings.HasPrefix(p.text[p.consumed:], s) {
		pos = p.consumed
	} else if n := strings.Index(p.text[p.consumed:], "\n"+s); n >= 0 {
		pos = p.consumed + n + 1
	}
	eof := strings.TrimSuffix(s, "\n")
	n := len(p.text) - len(eof)
	atEOF := eof != "" && !strings.HasSuffix(p.text, "\n") && n >= p.consumed && (n == 0 || p.text[n-1] == '\n') && strings.HasSuffix(p.text, eof)
	if atEOF && pos >= 0 {
		return "", false
	} // repeated line with ambiguous terminator
	if atEOF {
		p.consumed = len(p.text)
		return eof, true
	}
	if pos >= 0 {
		p.consumed = pos + len(s)
		return s, true
	}
	return "", false
}

// Parse only Lore file diff --diff3 output for the validated exact pins.
// Do not diff the parent files: both may contain non-overlapping clean changes.
func nativeEditorSegments(marked, base, source, target string) ([]mirrorEditorSegment, bool) {
	if len(marked) > maxNativeMarkedBytes || !utf8.ValidString(marked) || hasNativeMarker(base) || hasNativeMarker(source) || hasNativeMarker(target) {
		return nil, false
	}
	const (
		clean = iota
		ours
		original
		theirs
	)
	stage := clean
	var contexts, src, anc, dst strings.Builder
	var segments []mirrorEditorSegment
	flush := func() {
		if contexts.Len() > 0 {
			frag := contexts.String()
			segments = append(segments, mirrorEditorSegment{Kind: "clean", Text: &frag})
			contexts.Reset()
		}
	}
	a, b, c := pinnedLines{text: source}, pinnedLines{text: base}, pinnedLines{text: target}
	hunks := 0
	for line := range strings.SplitAfterSeq(marked, "\n") {
		label := nativeMarkerKind(strings.TrimSuffix(line, "\n"))
		if label != "" && !strings.HasSuffix(line, "\n") {
			return nil, false
		}
		switch label {
		case nativeOurs:
			if stage != clean || hunks >= maxNativeHunks {
				return nil, false
			}
			flush()
			stage = ours
		case nativeAncestor:
			if stage != ours {
				return nil, false
			}
			stage = original
		case nativeSplit:
			if stage != original {
				return nil, false
			}
			stage = theirs
		case nativeTheirs:
			if stage != theirs {
				return nil, false
			}
			x, ok := a.match(src.String())
			if !ok {
				return nil, false
			}
			if _, ok := b.match(anc.String()); !ok {
				return nil, false
			}
			y, ok := c.match(dst.String())
			if !ok || x == y {
				return nil, false
			}
			segments = append(segments, mirrorEditorSegment{Kind: "conflict", Source: &x, Target: &y})
			src.Reset()
			anc.Reset()
			dst.Reset()
			stage = clean
			hunks++
		default:
			// Marker controls always end in LF even on a CRLF source. Unexpected
			// partial/malformed control records must not be mistaken for data.
			if nativeMarkerKind(strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")) != "" {
				return nil, false
			}
			switch stage {
			case clean:
				contexts.WriteString(line)
			case ours:
				src.WriteString(line)
			case original:
				anc.WriteString(line)
			case theirs:
				dst.WriteString(line)
			}
		}
	}
	if stage != clean || hunks == 0 {
		return nil, false
	}
	flush()
	return segments, true
}
