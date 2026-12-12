package repoapi

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/mirrorjob"
)

func TestParseMirrorReplayRange(t *testing.T) {
	zero, root, tip, foreign := strings.Repeat("0", 64), strings.Repeat("1", 64), strings.Repeat("2", 64), strings.Repeat("3", 64)
	event := func(name, payload string) loreEvent { return loreEvent{TagName: name, Data: json.RawMessage(payload)} }
	header := event("revisionHistory", `{"repository":"repo","branch":"branch"}`)
	entry := func(rev, p1, p2 string) loreEvent {
		return event("revisionHistoryEntry", `{"revision":"`+rev+`","parent":["`+p1+`","`+p2+`"]}`)
	}
	message := func(title string) loreEvent {
		return event("metadata", `{"key":"message","value":{"data":"`+title+`"}}`)
	}
	end := event("complete", `{"status":0}`)
	rows := []loreEvent{header, entry(tip, root, zero), message("second"), entry(root, zero, zero), message("first"), end}
	want := []mirrorjob.ReplayRevision{{ID: root, Message: "first"}, {ID: tip, Message: "second"}}
	if got, err := parseMirrorReplayRange(rows, "repo", "branch", "", tip); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("linear range = %+v, %v", got, err)
	}
	if got, err := parseMirrorReplayRange(rows, "repo", "branch", root, tip); err != nil || !reflect.DeepEqual(got, want[1:]) {
		t.Fatalf("anchored range = %+v, %v", got, err)
	}
	for _, match := range []struct {
		name, branch, base string
		rows               []loreEvent
	}{
		{"other branch", "other", "", rows},
		{"missing ancestry", "branch", foreign, rows},
		{"merge would flatten ancestry", "branch", "", []loreEvent{header, entry(tip, root, foreign), message("merged"), entry(root, zero, zero), message("first"), end}},
		{"missing message", "branch", "", []loreEvent{header, entry(tip, root, zero), entry(root, zero, zero), message("first"), end}},
	} {
		t.Run(match.name, func(t *testing.T) {
			if got, err := parseMirrorReplayRange(match.rows, "repo", match.branch, match.base, tip); !errors.Is(err, mirrorjob.ErrReplayAncestry) || got != nil {
				t.Fatalf("unverified range = %+v, %v", got, err)
			}
		})
	}
}
