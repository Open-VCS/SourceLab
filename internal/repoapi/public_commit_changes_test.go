package repoapi

import (
	"fmt"
	"strings"
	"testing"
)

func TestPublicCommitHistoryProofRequiresExactRepositoryAndParentChain(t *testing.T) {
	native, head, ancestor := strings.Repeat("a", 32), strings.Repeat("1", 64), strings.Repeat("2", 64)
	header := func(id string) string {
		return fmt.Sprintf("{\"tagName\":\"revisionHistory\",\"data\":{\"repository\":%q}}\n", id)
	}
	entry := func(rev, parent string) string {
		return fmt.Sprintf("{\"tagName\":\"revisionHistoryEntry\",\"data\":{\"revision\":%q,\"parent\":[%q,%q]}}\n", rev, parent, emptyCommitParent)
	}
	rows := entry(head, ancestor) + entry(ancestor, emptyCommitParent)
	for _, tt := range []struct {
		name, events string
		want         bool
	}{
		{"public ancestry", header(native) + rows, true},
		{"foreign repository", header(strings.Repeat("b", 32)) + rows, false},
		{"wrong head", header(native) + entry(ancestor, emptyCommitParent), false},
		{"disconnected history", header(native) + entry(head, ancestor) + entry(strings.Repeat("3", 64), emptyCommitParent), false},
		{"unbound history", rows, false},
		{"duplicate repository header", header(native) + header(native) + rows, false},
		{"unverified prefix", rows + header(native), false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := verifiedPublicCommitHistory(map[string]branchParents{}, native, head, parseLoreEvents(tt.events)); got != tt.want {
				t.Fatalf("history accepted=%t, want %t", got, tt.want)
			}
		})
	}
}
