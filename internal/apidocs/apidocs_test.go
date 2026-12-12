package apidocs

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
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

// routePattern validates a resolved "METHOD /path" registration candidate.
var routePattern = regexp.MustCompile(`^(GET|HEAD|POST|PUT|PATCH|DELETE|OPTIONS|CONNECT|TRACE) (/\S*)$`)

// stringExpr resolves a compile-time string expression made of literals,
// constant identifiers, and package-qualified constants. It returns false for
// anything that is not provably constant, so the coverage check never guesses.
func stringExpr(expr ast.Expr, resolve func(string) (string, bool)) (string, bool) {
	switch e := expr.(type) {
	case *ast.BasicLit:
		if e.Kind != token.STRING {
			return "", false
		}
		s, err := strconv.Unquote(e.Value)
		return s, err == nil
	case *ast.ParenExpr:
		return stringExpr(e.X, resolve)
	case *ast.BinaryExpr:
		if e.Op != token.ADD {
			return "", false
		}
		left, ok := stringExpr(e.X, resolve)
		if !ok {
			return "", false
		}
		right, ok := stringExpr(e.Y, resolve)
		if !ok {
			return "", false
		}
		return left + right, true
	case *ast.Ident:
		return resolve(e.Name)
	case *ast.SelectorExpr:
		pkg, ok := e.X.(*ast.Ident)
		if !ok {
			return "", false
		}
		return resolve(pkg.Name + "." + e.Sel.Name)
	}
	return "", false
}

// addDocumentedPattern records a resolved registration when it is part of the
// public HTTP contract. The static web handler and non-API mounts are ignored.
func addDocumentedPattern(patterns map[string]string, value string) {
	match := routePattern.FindStringSubmatch(value)
	if match == nil {
		return
	}
	method, path := match[1], match[2]
	if path == "/" {
		return
	}
	if !strings.HasPrefix(path, "/api/") && path != "/health" && path != "/ready" && !strings.HasPrefix(path, "/api-docs") {
		return
	}
	patterns[method+" "+path] = path
}

// documentedPatterns parses route registrations from the API packages and the
// command wiring. Package and function-level string constants are resolved so
// concatenated registrations count; unresolved (dynamic) expressions are
// skipped rather than guessed at.
func documentedPatterns(t *testing.T) map[string]string {
	t.Helper()
	dirs := []string{
		".",
		"../authapi",
		"../deviceapi",
		"../projectapi",
		"../issueapi",
		"../repoapi",
		"../adminapi",
		"../markdownembed",
		"../workaccess",
		"../workdirectory",
		"../workfeed",
		"../workqueue",
		"../../cmd/sourcelab",
	}

	type packageSource struct {
		name  string
		files []*ast.File
	}
	fset := token.NewFileSet()
	packages := make(map[string]*packageSource)
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("read %s: %v", dir, err)
		}
		source := &packageSource{}
		for _, entry := range entries {
			name := entry.Name()
			if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				continue
			}
			full := filepath.Join(dir, name)
			file, err := parser.ParseFile(fset, full, nil, 0)
			if err != nil {
				t.Fatalf("parse %s: %v", full, err)
			}
			if source.name == "" {
				source.name = file.Name.Name
			}
			source.files = append(source.files, file)
		}
		if source.name != "" {
			packages[source.name] = source
		}
	}

	// Resolve package-level constants to a fixed point. Qualified names use the
	// same package-name index, which is enough because route constants are
	// unique per package in this repository.
	consts := make(map[string]map[string]string)
	resolveQualified := func(name string) (string, bool) {
		pkg, symbol, ok := strings.Cut(name, ".")
		if !ok {
			return "", false
		}
		value, ok := consts[pkg][symbol]
		return value, ok
	}
	for changed := true; changed; {
		changed = false
		for pkgName, source := range packages {
			pkgConsts := consts[pkgName]
			if pkgConsts == nil {
				pkgConsts = make(map[string]string)
				consts[pkgName] = pkgConsts
			}
			for _, file := range source.files {
				for _, decl := range file.Decls {
					gen, ok := decl.(*ast.GenDecl)
					if !ok || (gen.Tok != token.CONST && gen.Tok != token.VAR) {
						continue
					}
					for _, spec := range gen.Specs {
						values, ok := spec.(*ast.ValueSpec)
						if !ok {
							continue
						}
						for i, ident := range values.Names {
							if i >= len(values.Values) {
								continue
							}
							resolve := func(name string) (string, bool) {
								if value, ok := pkgConsts[name]; ok {
									return value, true
								}
								return resolveQualified(name)
							}
							if value, ok := stringExpr(values.Values[i], resolve); ok {
								if _, exists := pkgConsts[ident.Name]; !exists {
									pkgConsts[ident.Name] = value
									changed = true
								}
							}
						}
					}
				}
			}
		}
	}

	patterns := make(map[string]string)
	for pkgName, source := range packages {
		pkgConsts := consts[pkgName]
		for _, file := range source.files {
			for _, decl := range file.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Body == nil {
					continue
				}
				// Function-local constants and variables shadow the package index.
				local := make(map[string]string)
				resolve := func(name string) (string, bool) {
					if value, ok := local[name]; ok {
						return value, true
					}
					if value, ok := pkgConsts[name]; ok {
						return value, true
					}
					return resolveQualified(name)
				}
				for changed := true; changed; {
					changed = false
					ast.Inspect(fn.Body, func(node ast.Node) bool {
						switch statement := node.(type) {
						case *ast.DeclStmt:
							gen, ok := statement.Decl.(*ast.GenDecl)
							if !ok || (gen.Tok != token.CONST && gen.Tok != token.VAR) {
								return true
							}
							for _, spec := range gen.Specs {
								values, ok := spec.(*ast.ValueSpec)
								if !ok {
									continue
								}
								for i, ident := range values.Names {
									if i >= len(values.Values) {
										continue
									}
									if value, ok := stringExpr(values.Values[i], resolve); ok {
										if _, exists := local[ident.Name]; !exists {
											local[ident.Name] = value
											changed = true
										}
									}
								}
							}
						case *ast.AssignStmt:
							if statement.Tok != token.DEFINE && statement.Tok != token.ASSIGN {
								return true
							}
							for i, lhs := range statement.Lhs {
								ident, ok := lhs.(*ast.Ident)
								if !ok || i >= len(statement.Rhs) {
									continue
								}
								if value, ok := stringExpr(statement.Rhs[i], resolve); ok {
									if _, exists := local[ident.Name]; !exists {
										local[ident.Name] = value
										changed = true
									}
								}
							}
						}
						return true
					})
				}
				ast.Inspect(fn.Body, func(node ast.Node) bool {
					call, ok := node.(*ast.CallExpr)
					if !ok {
						return true
					}
					selector, ok := call.Fun.(*ast.SelectorExpr)
					if !ok || (selector.Sel.Name != "HandleFunc" && selector.Sel.Name != "Handle") || len(call.Args) == 0 {
						return true
					}
					if value, ok := stringExpr(call.Args[0], resolve); ok {
						addDocumentedPattern(patterns, value)
					}
					return true
				})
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
