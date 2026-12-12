package main

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Open-VCS/VersionLab/internal/repometadata"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func builtMetadataMCP(t *testing.T) string {
	t.Helper()
	if fixture := os.Getenv("VERSIONLAB_TEST_METADATA_MCP"); fixture != "" {
		return fixture
	}
	bin := filepath.Join(t.TempDir(), "versionlab-mcp")
	goBinary := filepath.Join(runtime.GOROOT(), "bin", "go")
	if runtime.GOOS == "windows" {
		bin += ".exe"
		goBinary += ".exe"
	}
	cmd := exec.CommandContext(t.Context(), goBinary, "build", "-o", bin, "./cmd/versionlab-mcp")
	cmd.Dir = filepath.Join("..", "..")
	if log, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build discarded MCP test fixture: %v\n%s", err, log)
	}
	return bin
}

func runRepositoryMetadataMCP(t *testing.T, binary string, h http.Handler, repo, other, token string) func() {
	t.Helper()
	const tool = "versionlab_get_repository_metadata"
	var requests atomic.Int64
	tls := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Method != http.MethodGet || (r.URL.Path != repometadata.Path(repo) && r.URL.Path != repometadata.Path(other)) ||
			r.Header.Get("Authorization") != "Bearer "+token {
			t.Error("MCP process made a non-metadata request")
		}
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(tls.Close)
	temp := t.TempDir()
	ca, secret := filepath.Join(temp, "ca.pem"), filepath.Join(temp, "metadata-token")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: tls.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(secret, []byte(token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	connect := func(id string) *mcp.ClientSession {
		t.Helper()
		cmd := exec.CommandContext(ctx, binary, "-origin", tls.URL, "-repository", id, "-token-file", secret)
		cmd.Env = append(os.Environ(), "SSL_CERT_FILE="+ca)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		client := mcp.NewClient(&mcp.Implementation{Name: "disposable-versionlab-mcp-test", Version: "1.0.0"}, nil)
		session, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd, MaxLineLength: 128 << 10}, nil)
		if err != nil {
			t.Fatalf("MCP stdio initialize failed: %v", err)
		}
		t.Cleanup(func() {
			if err := session.Close(); err != nil {
				t.Errorf("MCP stdio exit: %v", err)
			}
			if strings.Contains(stderr.String(), token) {
				t.Error("MCP process copied a bearer to stderr")
			}
		})
		return session
	}
	call := func(session *mcp.ClientSession, args any) *mcp.CallToolResult {
		t.Helper()
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
		if err != nil {
			t.Fatalf("MCP tools/call failed: %v", err)
		}
		encoded, err := json.Marshal(result)
		if err != nil || bytes.Contains(encoded, []byte(token)) {
			t.Fatal("MCP result serialization leaked a secret")
		}
		return result
	}
	session := connect(repo)
	list, err := session.ListTools(ctx, nil)
	if err != nil || len(list.Tools) != 1 || list.Tools[0].Name != tool ||
		list.Tools[0].Annotations == nil || !list.Tools[0].Annotations.ReadOnlyHint {
		t.Fatalf("unexpected MCP tools/list: %v", err)
	}
	foreignArgument := map[string]any{"repository_id": other}
	if result := call(session, foreignArgument); !result.IsError || requests.Load() != 0 {
		t.Fatal("MCP accepted caller-selected repository or touched the network")
	}
	result := call(session, map[string]any{})
	encoded, _ := json.Marshal(result.StructuredContent)
	var meta repometadata.Metadata
	if result.IsError || json.Unmarshal(encoded, &meta) != nil || meta.ID != repo || meta.Slug != "example" ||
		meta.Description != "description from VersionLab" || requests.Load() != 1 {
		t.Fatalf("MCP stdio result did not come from real TLS VersionLab for the configured repository: %v", result.IsError)
	}
	wrongScope := connect(other)
	if result := call(wrongScope, map[string]any{}); !result.IsError || result.StructuredContent != nil || requests.Load() != 2 {
		t.Fatal("MCP configured for another repository escaped bearer scope")
	}
	return func() {
		t.Helper()
		if result := call(session, map[string]any{}); !result.IsError || result.StructuredContent != nil || requests.Load() != 3 {
			t.Fatal("running MCP process retained metadata access after revocation")
		}
	}
}
