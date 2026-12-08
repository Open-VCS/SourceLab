package repoapi

import (
	"strings"
	"testing"
)

func TestNativeFileLockRequiresAuthoritativeCompleteRecord(t *testing.T) {
	pin := fileLockPin{Branch: strings.Repeat("a", 32), Path: "asset.uasset"}
	const zero = `{"tagName":"lockFileQueryBegin","data":{"count":0}}`
	const one = `{"tagName":"lockFileQueryBegin","data":{"count":1}}`
	const done = `{"tagName":"complete","data":{"status":0}}`
	match := `{"tagName":"lockFileQuery","data":{"branch":"` + pin.Branch + `","path":"asset.uasset","owner":"writer","lockedAt":123}}`
	for _, want := range []struct {
		trace string
		owner string
	}{
		{zero + "\n" + done, ""},
		{one + "\n" + match + "\n" + done, "writer"},
	} {
		v, err := parseNativeFileLock(parseLoreEvents(want.trace), pin)
		if err != nil || v.Owner != want.owner {
			t.Fatalf("unexpected parsed lock %+v: %v", v, err)
		}
	}
	for _, raw := range []string{zero, one + "\n" + done, one + "\n" + done + "\n" + match,
		one + "\n" + strings.Replace(match, "asset.uasset", "other.uasset", 1) + "\n" + done,
		one + "\n" + match + "\n" + match + "\n" + done, zero + "\n" + strings.Replace(done, "0", "5", 1)} {
		if lock, err := parseNativeFileLock(parseLoreEvents(raw), pin); err == nil {
			t.Fatalf("unverifiable native status decoded as %+v", lock)
		}
	}
}
