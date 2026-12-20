package projectapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/apidocs"
)

// Pause routes are generated from settings at registration time; the general
// OpenAPI coverage test intentionally only resolves static route expressions.
func TestTeamPauseRoutesAreDocumented(t *testing.T) {
	mux := http.NewServeMux()
	apidocs.Register(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, apidocs.SpecPath, nil))
	var doc struct {
		Paths map[string]map[string]json.RawMessage
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	teamPauseAPI{}.register(func(pattern string, _ func(http.ResponseWriter, *http.Request)) {
		method, path, _ := strings.Cut(pattern, " ")
		if _, ok := doc.Paths[path][strings.ToLower(method)]; !ok {
			t.Errorf("registered Team policy route %s is missing from the served OpenAPI", pattern)
		}
	})
}
