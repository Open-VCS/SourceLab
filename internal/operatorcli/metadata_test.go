package operatorcli

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/repometadata"
)

func TestMetadataCLIUsesOnlyExactHTTPSReadEndpoint(t *testing.T) {
	id := "dfffa6d8-5cc3-4ff0-8bd1-3e7bd826328c"
	_, token, _, err := repometadata.Issue()
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != repometadata.Path(id) || r.Header.Get("Authorization") != "Bearer "+token ||
			r.Header.Get("Cookie") != "" || r.URL.RawQuery != "" {
			t.Error("request escaped the intended repository metadata API")
		}
		_ = json.NewEncoder(w).Encode(repometadata.Metadata{ID: id, Owner: "owner", Slug: "some-repo"})
	}))
	defer server.Close()
	origin, err := metadataOrigin(server.URL + "/")
	if err != nil || origin != server.URL {
		t.Fatalf("redirected or malformed HTTPS origin: %q %v", origin, err)
	}
	got, err := repometadata.Fetch(t.Context(), server.Client(), origin, id, token)
	if err != nil || got.ID != id || got.Slug != "some-repo" {
		t.Fatalf("metadata read: %+v %v", got, err)
	}
	for _, bad := range []string{"http://server.test", "https://secret@server.test", "https://server.test/?raw", "https://server.test/a", "https://server.test/#"} {
		if _, err := metadataOrigin(bad); !errors.Is(err, errUsage) {
			t.Errorf("accepted unsafe or incorrect origin: %q", bad)
		}
	}
	if repometadata.NewHTTPClient().Transport.(*http.Transport).Proxy != nil ||
		!errors.Is(repometadata.NewHTTPClient().CheckRedirect(nil, nil), http.ErrUseLastResponse) {
		t.Fatal("credentials could follow a proxy or redirect")
	}
}

func TestMetadataCLIRejectsMalformedSecretBeforeDial(t *testing.T) {
	f, err := os.Create(filepath.Join(t.TempDir(), "input"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString("bad secret"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	var out, diagnostics bytes.Buffer
	err = run(t.Context(), []string{"metadata", "https://example.test", "dfffa6d8-5cc3-4ff0-8bd1-3e7bd826328c"}, f, &out, &diagnostics)
	if err == nil || strings.Contains(err.Error(), "bad secret") || out.Len() != 0 || diagnostics.Len() != 0 {
		t.Fatalf("malformed secret was not rejected quietly: %v", err)
	}
}
