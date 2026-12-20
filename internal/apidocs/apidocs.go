// Package apidocs serves SourceLab's OpenAPI description and a small,
// self-contained Swagger-style browser for it.
//
// It deliberately has no runtime dependency on a CDN or any other network
// resource: the HTML/JS page is embedded in the binary and fetches the same
// server's spec document. Routes:
//
//	GET /api-docs/openapi.json  OpenAPI 3 document
//	GET /api-docs/ui            redirect to the UI
//	GET /api-docs/ui/           embedded UI
package apidocs

import (
	_ "embed"
	"net/http"
	"strings"
)

const (
	// SpecPath is the canonical location of the OpenAPI document.
	SpecPath = "/api-docs/openapi.json"
	// UIPath is the trailing-slash UI mount point.
	UIPath = "/api-docs/ui/"
)

//go:embed ui.html
var uiHTML string

// Register mounts the OpenAPI document and the UI on mux. It only adds routes
// under /api-docs and never touches existing handlers.
func Register(mux *http.ServeMux) {
	mux.HandleFunc("GET "+SpecPath, serveSpec)
	mux.HandleFunc("GET /api-docs/ui", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, UIPath, http.StatusMovedPermanently)
	})
	mux.HandleFunc("GET "+UIPath, serveUI)
}

// Keep the newer teamNamespace paths reviewable without moving the baseline spec.
var openAPISpec = strings.Replace(openAPISpecJSON, `"paths": {`, `"paths": {`+teamNamespaceOwnershipSpecPaths+teamNamespaceInvitationsSpecPaths+instanceServiceAccountSpecPaths+webPolicySpecPaths+coverageSpecPaths+teamMilestonePaths+issueDependencyPaths+issueDuplicatePaths+teamReportingTokenPaths+issueFieldPaths+labelBotPaths+deploymentTargetPaths, 1)

// Spec returns the raw OpenAPI 3 JSON document.
func Spec() []byte {
	return []byte(openAPISpec)
}

func serveSpec(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(Spec())
}

func serveUI(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write([]byte(uiHTML))
}
