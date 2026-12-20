package main

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/internaltls"
)

func TestOfficialLoreAlternateHTTPSAuthPort(t *testing.T) {
	testOfficialLoreAuthPort(t, false)
}

func TestOfficialLoreSharedPort(t *testing.T) {
	testOfficialLoreAuthPort(t, true)
}

func testOfficialLoreAuthPort(t *testing.T, shared bool) {
	t.Helper()
	cli, server := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
	if cli == "" || server == "" {
		t.Skip("set official Lore CLI and server paths")
	}
	webPort, lorePort, healthPort, authPort := freePort(t), freePort(t), freePort(t), freePort(t)
	site := newRestoreDrillSite(t, cli, server, webPort, lorePort, healthPort)
	content, err := os.ReadFile(site.config)
	if err != nil {
		t.Fatal(err)
	}
	cfg := string(content)
	internalWeb := site.webURL
	var tlsFront *httptest.Server
	authCA := filepath.Join(site.lore, "internal-tls", "ca.crt")
	if shared {
		// This alias is standard on Ubuntu runners. Use that local IPv6 route
		// so the two names are separate without editing the machine's DNS.
		const nativeHost = "ip6-localhost"
		if ips, err := net.LookupIP(nativeHost); err != nil || len(ips) == 0 {
			t.Skip("stock shared-port fixture needs the ip6-localhost loopback alias")
		}
		// A real HTTPS browser origin, independent of the auth listener.
		// Stock OIDC correctly refuses insecure approval URLs.
		webTarget, err := url.Parse(internalWeb)
		if err != nil {
			t.Fatal(err)
		}
		tlsFront = httptest.NewTLSServer(httputil.NewSingleHostReverseProxy(webTarget))
		t.Cleanup(tlsFront.Close)
		cfg = strings.Replace(cfg, internalWeb, tlsFront.URL, 1)
		site.webURL = tlsFront.URL
		authPort = lorePort
		certDir := filepath.Join(site.root, "public-auth-cert")
		_, ca, err := internaltls.Prepare(certDir, []string{"localhost"})
		if err != nil {
			t.Fatal(err)
		}
		authCA = filepath.Join(site.root, "auth-roots.pem")
		if err := os.WriteFile(authCA, ca, 0600); err != nil {
			t.Fatal(err)
		}
		oldLoreURL := site.loreURL
		site.loreURL = fmt.Sprintf("lores://%s:%d", nativeHost, lorePort)
		cfg = strings.Replace(cfg, oldLoreURL, site.loreURL, 1)
		cfg = strings.Replace(cfg, `bind_host = "127.0.0.1"`, `bind_host = "[::]"`, 1)
		cfg = strings.Replace(cfg, "[lore]\n", fmt.Sprintf("[lore]\nshared_port_enabled = true\nshared_port_grpc_port = %d\n", freePort(t)), 1)
		cfg = strings.Replace(cfg, "[security]\n", fmt.Sprintf("[security]\nlore_shared_auth_cert_file = %q\nlore_shared_auth_key_file = %q\nsystem_ca_file = %q\n",
			filepath.Join(certDir, "server.crt"), filepath.Join(certDir, "server.key"), authCA), 1)
	}
	authOrigin := fmt.Sprintf("https://localhost:%d", authPort)
	cfg += fmt.Sprintf("\n[authentication]\nlore_auth_url = %q\n", authOrigin)
	if shared {
		cfg += fmt.Sprintf("lore_discovery_issuer = %q\nlore_jwks_url = %q\n", authOrigin, authOrigin+"/.well-known/jwks.json")
	}
	if err := os.WriteFile(site.config, []byte(cfg), 0600); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(startMirrorProcess(t, site.root, internalWeb, site.config))
	if shared {
		// Each readiness request uses the shared router for a real authenticated
		// gRPC call. Run more checks than its connection budget so unused
		// healthcheck connections cannot silently exhaust it over time.
		for check := 1; check <= sharedLoreConnectionLimit+8; check++ {
			resp, err := tlsFront.Client().Get(site.webURL + "/ready")
			if err != nil {
				t.Fatalf("readiness check %d: %v", check, err)
			}
			body, err := io.ReadAll(resp.Body)
			resp.Body.Close()
			if err != nil || resp.StatusCode != http.StatusOK {
				t.Fatalf("readiness check %d: HTTP %d, %s (%v)", check, resp.StatusCode, body, err)
			}
		}
		// TCP routing must not displace the stock child's public UDP binding.
		l, err := net.ListenPacket("udp", fmt.Sprintf("[::]:%d", lorePort))
		if err == nil {
			_ = l.Close()
			t.Fatal("official Lore did not retain the public UDP port")
		}
		if !errors.Is(err, syscall.EADDRINUSE) {
			t.Fatalf("cannot verify official Lore UDP binding: %v", err)
		}
	}
	admin := newSessionClient(t, site.webURL)
	if tlsFront != nil {
		admin.http.Transport = tlsFront.Client().Transport
	}
	admin.register(t, "port-admin", "port-admin@example.test", "disposable-port-fixture-password")
	var team, project struct{ ID string }
	drillJSON(t, admin, "POST", "/api/v1/teams", map[string]string{"name": "TLS lab", "slug": "tls-lab"}, &team, 201)
	drillJSON(t, admin, "POST", "/api/v1/teams/"+team.ID+"/projects", map[string]string{"name": "Project", "slug": "project"}, &project, 201)
	var repo struct {
		ID     string `json:"id"`
		Remote string `json:"lore_remote_name"`
	}
	drillJSON(t, admin, "POST", "/api/v1/projects/"+project.ID+"/repos", map[string]any{
		"slug": "alternate-port", "visibility": "private", "initialize_readme": true,
	}, &repo, 201)

	roots := filepath.Join(site.root, "client-roots.pem")
	var bundle []byte
	for _, name := range []string{filepath.Join(site.lore, "tls", "ca.crt"), authCA} {
		pem, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		bundle = append(append(bundle, pem...), '\n')
	}
	if err := os.WriteFile(roots, bundle, 0600); err != nil {
		t.Fatal(err)
	}
	if shared {
		workspace := workspaceFor(t, site.db, site.workspaces, repo.ID)
		path := filepath.Join(workspace, ".lore", "config.toml")
		nativeConfig, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		prior := fmt.Sprintf("lores://127.0.0.1:%d", freePort(t))
		migrating := strings.Replace(string(nativeConfig), site.loreURL, prior, 1)
		if migrating == string(nativeConfig) {
			t.Fatal("fixture config did not persist the native address")
		}
		if err := os.WriteFile(path, []byte(migrating), 0600); err != nil {
			t.Fatal(err)
		}
		var result struct {
			Branches []struct{ Name, Revision string }
		}
		drillJSON(t, admin, http.MethodGet, "/api/v1/repos/"+repo.ID+"/branches", nil, &result, http.StatusOK)
		if len(result.Branches) != 1 || result.Branches[0].Name != "main" || len(result.Branches[0].Revision) != 64 {
			t.Fatalf("upgraded Branches did not return its original committed main: %+v", result)
		}
		after, err := os.ReadFile(path)
		if err != nil || string(after) != string(nativeConfig) {
			t.Fatal("only the managed workspaces' obsolete remote URL should change")
		}
	}
	remote := site.loreURL + "/" + repo.Remote
	e2eProveInteractiveLogin(t, cli, site.root, roots, site.webURL, remote, repo.Remote, admin)
	if shared {
		// This uses the stock CLI and an approved identity to lock and
		// release a file via the same authority used to clone and push.
		variant := strings.ReplaceAll(t.Name(), "/", "-")
		clone := filepath.Join(site.root, variant+"-interactive-verify")
		home := filepath.Join(site.root, variant+"-interactive-home")
		e2eLoreRun(t, cli, clone, home, roots, "--remote", "lock", "acquire", "--", "README.md")
		e2eLoreRun(t, cli, clone, home, roots, "--remote", "lock", "release", "--", "README.md")
		e2eLoreRun(t, cli, clone, home, roots, "sync", "@LATEST")
		e2eProveOIDCDeviceLogin(t, cli, site.root, roots, site.webURL, remote, repo.Remote, admin)

		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(bundle) {
			t.Fatal("no fixture roots")
		}
		client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}}}
		for _, path := range []string{"/", "/device", "/api/v1/admin/configuration", "/api/v1/auth/device/approve"} {
			res, err := client.Get(authOrigin + path)
			if err != nil {
				t.Fatal(err)
			}
			_ = res.Body.Close()
			if res.StatusCode != http.StatusNotFound {
				t.Fatalf("auth listener served %s with %d", path, res.StatusCode)
			}
		}
	}
}
