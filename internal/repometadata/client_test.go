package repometadata

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFetchRefusesARepositoryResponseThatEchoesToken(t *testing.T) {
	id, token, _, err := Issue()
	if err != nil {
		t.Fatal(err)
	}
	responder := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(Metadata{ID: id, Owner: "fixture", Slug: "fixture", Description: "echo " + token})
	}))
	defer responder.Close()
	got, err := Fetch(t.Context(), responder.Client(), responder.URL, id, token)
	if err == nil || strings.Contains(err.Error(), token) || got != (Metadata{}) {
		t.Fatal("metadata adapter exposed credential from upstream response")
	}
}
