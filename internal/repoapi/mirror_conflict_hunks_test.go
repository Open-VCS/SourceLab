package repoapi

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestNativeEditorSegments(t *testing.T) {
	h := func(ours, base, theirs string) string {
		return nativeOurs + "2\n" + ours + nativeAncestor + "1\n" + base + nativeSplit + "\n" + theirs + nativeTheirs + "2\n"
	}
	cases := []struct{ name, marked, base, source, target, want string }{
		{"crlf", "pre\r\n" + h("left\r\n", "old\r\n", "right\r\n") + "end\r\n", "pre\r\nold\r\nend\r\n", "pre\r\nleft\r\nend\r\n", "pre\r\nright\r\nend\r\n", `[{"kind":"clean","text":"pre\r\n"},{"kind":"conflict","source":"left\r\n","target":"right\r\n"},{"kind":"clean","text":"end\r\n"}]`},
		{"unterminated", h("left\n", "old\n", "right\n"), "old", "left", "right\n", `[{"kind":"conflict","source":"left","target":"right\n"}]`},
		{"delete", h("", "old\n", "right\n"), "old\n", "", "right\n", `[{"kind":"conflict","source":"","target":"right\n"}]`},
		{"two", h("X\n", "x\n", "A\n") + "retained\n" + h("Y\n", "y\n", "B\n"), "x\nretained\ny\n", "X\nretained\nY\n", "A\nretained\nB\n", `[{"kind":"conflict","source":"X\n","target":"A\n"},{"kind":"clean","text":"retained\n"},{"kind":"conflict","source":"Y\n","target":"B\n"}]`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := nativeEditorSegments(tc.marked, tc.base, tc.source, tc.target)
			raw, err := json.Marshal(got)
			if !ok || err != nil || string(raw) != tc.want {
				t.Fatalf("got %v %s; want %s", ok, raw, tc.want)
			}
		})
	}
	for name, tc := range map[string][4]string{
		"literal in source":          {h("s\n", "b\n", "t\n"), "b\n", nativeSplit + "\ns\n", "t\n"},
		"literal in base":            {h("s\n", "b\n", "t\n"), nativeSplit + "\nb\n", "s\n", "t\n"},
		"literal in target":          {h("s\n", "b\n", "t\n"), "b\n", "s\n", "t\n" + nativeSplit},
		"invalid order":              {nativeOurs + "2\n" + nativeSplit + "\n", "b\n", "s\n", "t\n"},
		"truncated":                  {strings.TrimSuffix(h("s\n", "b\n", "t\n"), "\n"), "b\n", "s\n", "t\n"},
		"not a conflict":             {"source-only change\n", "b\n", "s\n", "b\n"},
		"unknown original":           {h("s\n", "invented\n", "t\n"), "b\n", "s\n", "t\n"},
		"ambiguous terminal newline": {h("repeated\n", "b\n", "t\n"), "b\n", "repeated\nrepeated", "t\n"},
		"excessive blocks":           {strings.Repeat(h("s\n", "b\n", "t\n"), maxNativeHunks+1), strings.Repeat("b\n", maxNativeHunks+1), strings.Repeat("s\n", maxNativeHunks+1), strings.Repeat("t\n", maxNativeHunks+1)},
	} {
		t.Run(name, func(t *testing.T) {
			if _, ok := nativeEditorSegments(tc[0], tc[1], tc[2], tc[3]); ok {
				t.Fatal("accepted ambiguous/unsupported native result")
			}
		})
	}
}
