package repoapi

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
)

func TestVerifyNativeBranchProtectionMetadata(t *testing.T) {
	id := strings.Repeat("a", 32)
	event := func(key, typ string, value any) loreEvent {
		var data loreMetadata
		data.Key = key
		data.Value.TagName = typ
		data.Value.Data, _ = json.Marshal(value)
		raw, _ := json.Marshal(data)
		return loreEvent{TagName: "metadata", Data: raw}
	}
	bound := event("id", "binary", base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0xaa}, 16)))
	wrong := event("id", "binary", base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0xaa}, 15)))
	on, off := event("protect", "boolean", true), event("protect", "boolean", false)
	for _, unusual := range [][]loreEvent{
		{on}, {bound}, {on, wrong}, {bound, bound, on}, {bound, off, on},
		{bound, event("protect", "boolean", nil)}, {bound, event("protect", "string", "false")},
	} {
		if result := verifiedBranchProtection(unusual, id); result != nil {
			t.Fatalf("invalid or ambiguous protection metadata was accepted: %+v", unusual)
		}
	}
	for want, item := range map[bool]loreEvent{true: on, false: off} {
		if got := verifiedBranchProtection([]loreEvent{item, bound}, id); got == nil || *got != want {
			t.Fatalf("incorrect explicit protection value %t", want)
		}
	}
}
