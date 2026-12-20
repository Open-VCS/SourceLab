package lore

import (
	"bytes"
	"testing"
)

func TestLoreFailureClassIsFixedAndBounded(t *testing.T) {
	for _, tt := range []struct{ message, want string }{
		{"Invalid peer certificate: UnknownIssuer (marker-private-host)", "TLS verification failed"},
		{"marker-private-token: unauthenticated", "access denied"},
		{"connection refused on marker-private-host", "network connection failed"},
		{"marker-private-path: no such file", "filesystem path unavailable"},
		{"marker-private-token", ""},
	} {
		if got := loreFailureKind(nil, []byte(tt.message)); got != tt.want {
			t.Errorf("diagnostic = %q, want fixed class %q", got, tt.want)
		}
	}
	var out loreFailureOutput
	data := bytes.Repeat([]byte("x"), 64<<10)
	if n, err := out.Write(data); n != len(data) || err != nil || out.Len() != 32<<10 {
		t.Fatalf("failure capture: accepted %d, kept %d, error %v", n, out.Len(), err)
	}
}
