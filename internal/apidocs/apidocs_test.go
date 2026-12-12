package apidocs

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// specDocument is the subset of OpenAPI the tests inspect.
type specDocument struct {
	OpenAPI string                                `json:"openapi"`
	Info    map[string]any                        `json:"info"`
	Paths   map[string]map[string]json.RawMessage `json:"paths"`
}

func parseSpec(t *testing.T) specDocument {
	t.Helper()
	var doc specDocument
	if err := json.Unmarshal(Spec(), &doc); err != nil {
		t.Fatalf("spec is not valid JSON: %v", err)
	}
	if doc.OpenAPI == "" {
		t.Fatal("spec is missing the openapi version")
	}
	if len(doc.Paths) == 0 {
		t.Fatal("spec has no paths")
	}
	return doc
}

func TestSpecDocumentIsValid(t *testing.T) {
	doc := parseSpec(t)
	if !strings.HasPrefix(doc.OpenAPI, "3.") {
		t.Fatalf("openapi version = %q, want 3.x", doc.OpenAPI)
	}
	if _, ok := doc.Info["title"]; !ok {
		t.Fatal("spec info is missing a title")
	}
	if _, ok := doc.Paths["/api/v1/auth/login"]; !ok {
		t.Fatal("spec is missing /api/v1/auth/login")
	}
}

// routePattern matches literal mux registrations such as
// mux.HandleFunc("GET /api/v1/auth/me", ...).
var routePattern = regexp.MustCompile(`HandleFunc\("([A-Z]+) (/[^"]*)"`)

// documentedPatterns scans the API packages and the command wiring for literal
// route registrations and returns method+path pairs.
func documentedPatterns(t *testing.T) map[string]string {
	t.Helper()
	dirs := []string{
		"../authapi",
		"../projectapi",
		"../issueapi",
		"../repoapi",
		"../adminapi",
		"../markdownembed",
		"../workaccess",
		"../workdirectory",
		"../workfeed",
		"../workqueue",
		"../../cmd/versionlab",
	}
	patterns := make(map[string]string)
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("read %s: %v", dir, err)
		}
		for _, entry := range entries {
			name := entry.Name()
			if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				continue
			}
			data, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				t.Fatalf("read %s: %v", name, err)
			}
			for _, match := range routePattern.FindAllStringSubmatch(string(data), -1) {
				method, path := match[1], match[2]
				// The static web handler is a catch-all, not an API route.
				if path == "/" {
					continue
				}
				// Only API, health, and documentation routes are part of the
				// public HTTP contract.
				if !strings.HasPrefix(path, "/api/") && path != "/health" && path != "/ready" && !strings.HasPrefix(path, "/api-docs") {
					continue
				}
				patterns[method+" "+path] = path
			}
		}
	}
	if len(patterns) == 0 {
		t.Fatal("found no registered routes to check")
	}
	return patterns
}

func TestEveryRegisteredRouteIsDocumented(t *testing.T) {
	doc := parseSpec(t)

	patterns := documentedPatterns(t)
	// Routes in this package are registered with concatenated constants, so the
	// source scan cannot see them; assert them explicitly.
	patterns["GET "+SpecPath] = SpecPath
	patterns["GET /api-docs/ui"] = "/api-docs/ui"
	patterns["GET "+UIPath] = UIPath

	for key, path := range patterns {
		method, _, _ := strings.Cut(key, " ")
		operations, ok := doc.Paths[path]
		if !ok {
			t.Errorf("registered route %q is missing from the spec paths", key)
			continue
		}
		if _, ok := operations[strings.ToLower(method)]; !ok {
			t.Errorf("spec path %q is missing method %s", path, method)
		}
	}
}

func TestRegisterServesSpecAndUI(t *testing.T) {
	mux := http.NewServeMux()
	Register(mux)

	t.Run("spec", func(t *testing.T) {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, SpecPath, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
			t.Fatalf("content type = %q, want application/json", ct)
		}
		var doc specDocument
		if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
			t.Fatalf("served spec is invalid JSON: %v", err)
		}
		if len(doc.Paths) == 0 {
			t.Fatal("served spec has no paths")
		}
	})

	t.Run("ui", func(t *testing.T) {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, UIPath, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/html") {
			t.Fatalf("content type = %q, want text/html", ct)
		}
		if !strings.Contains(rec.Body.String(), "/api-docs/openapi.json") {
			t.Fatal("UI does not reference the OpenAPI document")
		}
	})

	t.Run("ui redirect", func(t *testing.T) {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api-docs/ui", nil))
		if rec.Code != http.StatusMovedPermanently {
			t.Fatalf("status = %d, want 301", rec.Code)
		}
		if loc := rec.Header().Get("Location"); loc != UIPath {
			t.Fatalf("location = %q, want %q", loc, UIPath)
		}
	})
}
