package repoapi

import (
	"encoding/json"
	"testing"
)

func TestWikiHistoryOnlyReturnsExactPageChanges(t *testing.T) {
	const page = "Guides/Build.md"
	event := func(tag, data string) loreEvent { return loreEvent{TagName: tag, Data: json.RawMessage(data)} }
	complete := event("complete", `{"status":0}`)
	file := func(data string) loreEvent { return event("revisionDiffFile", data) }
	for _, tc := range []struct {
		name      string
		events    []loreEvent
		changed   bool
		expectErr bool
	}{
		{"unchanged", []loreEvent{complete}, false, false},
		{"different page", []loreEvent{file(`{"path":"Guides/Other.md","newIsFile":1}`), complete}, false, false},
		{"same page", []loreEvent{file(`{"path":"Guides/Build.md","newIsFile":1}`), complete}, true, false},
		{"moved exact page", []loreEvent{file(`{"path":"Guides/New.md","fromPath":"Guides/Build.md","oldIsFile":1}`), complete}, true, false},
		{"not a file", []loreEvent{file(`{"path":"Guides/Build.md/"}`), complete}, false, false},
		{"partial", []loreEvent{file(`{"path":"Guides/Build.md","newIsFile":1}`)}, false, true},
		{"after complete", []loreEvent{complete, file(`{"path":"Guides/Build.md","newIsFile":1}`)}, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := exactWikiHistoryDiff(tc.events, page)
			if got != tc.changed || (err != nil) != tc.expectErr {
				t.Fatalf("changed=%t, error=%v", got, err)
			}
		})
	}
}
