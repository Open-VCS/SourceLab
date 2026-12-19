package loreauth

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/loreserver"
	"github.com/Open-VCS/SourceLab/internal/testfixture"
)

type runnerLeaseFixture struct {
	grant atomic.Pointer[RunnerCheckoutGrant]
}

func (s *runnerLeaseFixture) FindRunnerCheckout(_ context.Context, lease string) (RunnerCheckoutGrant, bool, error) {
	g := s.grant.Load()
	if g == nil || g.Lease != lease {
		return RunnerCheckoutGrant{}, false, nil
	}
	return *g, true, nil
}

func TestRunnerCheckoutCredential(t *testing.T) {
	t.Run("access-and-lifetime", func(t *testing.T) { exerciseRunnerCheckout(t, "") })
	t.Run("official-client-exchange", func(t *testing.T) {
		lore := os.Getenv("SOURCELAB_TEST_LORE")
		if lore == "" {
			t.Skip("set SOURCELAB_TEST_LORE to the official Lore CLI")
		}
		exerciseRunnerCheckout(t, lore)
	})
}

func exerciseRunnerCheckout(t *testing.T, lore string) {
	ctx := t.Context()
	db := newSQLTestDB(t)
	now := time.Now().UTC().Truncate(time.Second)
	grant := RunnerCheckoutGrant{
		Lease:        "b7407622-c045-46d7-aa72-90398ce4501d",
		RepositoryID: "a7407622-c045-46d7-aa72-90398ce4501d",
		ActorID:      "alice", NativeID: strings.Repeat("a", 32), LeaseUntil: now.Add(3 * time.Minute),
	}
	if _, err := db.Exec("INSERT INTO users VALUES ('alice', 'Alice', false)"); err != nil {
		t.Fatal(err)
	}
	other := strings.Repeat("b", 32)
	for id, native := range map[string]string{grant.RepositoryID: grant.NativeID, "c7407622-c045-46d7-aa72-90398ce4501d": other} {
		if _, err := db.Exec(`INSERT INTO repositories (id,project_id,owner_id,visibility,lore_repository_id,provisioning_state)
  VALUES (?, 'p', 'alice', 'private', ?, 'active')`, id, native); err != nil {
			t.Fatal(err)
		}
	}
	var fixture runnerLeaseFixture
	fixture.grant.Store(&grant)
	var address, authURL string
	var listener net.Listener
	var err error
	if lore != "" {
		listener, err = net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = listener.Close() })
		address = listener.Addr().String()
		authURL = "http://" + address
	}
	service, err := New(Options{
		Issuer: authURL, PublicURL: authURL, Users: SQLUserDirectory{DB: db}, Repositories: SQLRepositoryAccess{DB: db},
		Tokens: RepositoryTokenStore{DB: db, Personal: SQLTokenStore{DB: db}, RunnerCheckout: &fixture},
		Now:    func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	if lore != "" {
		server := NewHTTPServer(address, service)
		go func() { _ = server.Serve(listener) }()
		t.Cleanup(func() { _ = server.Close() })
	}
	token, err := service.IssueRunnerCheckoutToken(ctx, grant.Lease)
	if err != nil {
		t.Fatal(err)
	}
	identity, err := service.tokens.Authenticate(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	if identity.Scopes != ScopeRead || identity.UserID != grant.ActorID ||
		identity.RepositoryID != grant.RepositoryID || !identity.ExpiresAt.Equal(now.Add(RunnerCheckoutLifetime)) {
		t.Fatalf("unexpected identity: %+v", identity)
	}
	for _, native := range []string{grant.NativeID, other} {
		permissions, err := service.identityPermissions(ctx, identity, "urc-"+native)
		if err != nil || (native == grant.NativeID && (len(permissions) != 1 || permissions[0] != "read")) ||
			(native == other && len(permissions) != 0) {
			t.Fatalf("%s: %v (%v)", native, permissions, err)
		}
	}
	exchanged, err := service.tokens.Issue(identity, "Alice")
	if err != nil {
		t.Fatal(err)
	}
	exchangedIdentity, err := service.tokens.Authenticate(ctx, exchanged)
	if err != nil || exchangedIdentity.JTI != identity.JTI || !exchangedIdentity.ExpiresAt.Equal(identity.ExpiresAt) {
		t.Fatalf("exchange changed signed lease or expiry: %+v (%v)", exchangedIdentity, err)
	}
	expanded, err := service.IssueForUser(identity.UserID, "Alice", identity.JTI, "lore:read lore:write", identity.ExpiresAt)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.tokens.Authenticate(ctx, expanded); err == nil {
		t.Fatal("write scope accepted")
	}
	shorter := grant
	shorter.LeaseUntil = now.Add(time.Minute)
	fixture.grant.Store(&shorter)
	brief, err := service.IssueRunnerCheckoutToken(ctx, grant.Lease)
	if err != nil {
		t.Fatal(err)
	}
	identity, err = service.tokens.Authenticate(ctx, brief)
	if err != nil || !identity.ExpiresAt.Equal(shorter.LeaseUntil) {
		t.Fatalf("token outlives lease: %+v (%v)", identity, err)
	}
	fixture.grant.Store(&grant)
	login := func(want bool) {
		t.Helper()
		if lore == "" {
			return
		}
		home := t.TempDir()
		command := exec.CommandContext(ctx, lore, "auth", "login", "lore://"+address+"/test", "--token-type", "api-key", "--auth-url", authURL, "--no-browser", "--non-interactive")
		command.Env = append(os.Environ(), "LORE_TOKEN="+token, "HOME="+home,
			"XDG_CONFIG_HOME="+filepath.Join(home, ".config"), "XDG_DATA_HOME="+filepath.Join(home, ".local", "share"))
		if out, err := command.CombinedOutput(); (err == nil) != want {
			t.Fatalf("stock Lore login success must be %v: %v\n%s", want, err, strings.ReplaceAll(string(out), token, "[redacted]"))
		}
	}
	login(true)
	for _, mutation := range []struct{ change, restore string }{
		{"UPDATE users SET suspended = true", "UPDATE users SET suspended = false"},
		{"UPDATE repositories SET lore_repository_id = '' WHERE lore_repository_id = '" + grant.NativeID + "'", "UPDATE repositories SET lore_repository_id = '" + grant.NativeID + "' WHERE lore_repository_id = ''"},
	} {
		if _, err := db.Exec(mutation.change); err != nil {
			t.Fatal(err)
		}
		if _, err := service.tokens.Authenticate(ctx, token); err == nil {
			t.Fatal("credential outlived live ACL change")
		}
		if _, err := db.Exec(mutation.restore); err != nil {
			t.Fatal(err)
		}
	}
	fixture.grant.Store(nil)
	// Even a legacy personal row with the same ID cannot resurrect a checkout.
	if _, err := db.Exec(`INSERT INTO lore_tokens VALUES ('alice', ?, ?, NULL, ?)`, ScopeRead, grant.LeaseUntil.Format(time.RFC3339), runnerCheckoutPrefix+grant.Lease); err != nil {
		t.Fatal(err)
	}
	if _, err := service.tokens.Authenticate(ctx, token); err == nil {
		t.Fatal("credential outlived retired lease")
	}
	if _, err := service.IssueRunnerCheckoutToken(ctx, grant.Lease); err == nil {
		t.Fatal("retired lease was minted again")
	}
	login(false)
}

func TestOfficialRunnerCheckoutAgainstNativeServer(t *testing.T) {
	lore, daemon := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
	if lore == "" || daemon == "" {
		t.Skip("set SOURCELAB_TEST_LORE and SOURCELAB_TEST_LORESERVER")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	grant := RunnerCheckoutGrant{Lease: "b7407622-c045-46d7-aa72-90398ce4501d",
		RepositoryID: "a7407622-c045-46d7-aa72-90398ce4501d", ActorID: "a9407622-c045-46d7-aa72-90398ce4501d",
		NativeID: strings.Repeat("a", 32), LeaseUntil: time.Now().Add(4 * time.Minute)}
	otherNative := strings.Repeat("b", 32)
	db := newSQLTestDB(t)
	if _, err := db.Exec("INSERT INTO users VALUES (?, 'Alice', false)", grant.ActorID); err != nil {
		t.Fatal(err)
	}
	for id, native := range map[string]string{grant.RepositoryID: grant.NativeID, "c7407622-c045-46d7-aa72-90398ce4501d": otherNative} {
		if _, err := db.Exec(`INSERT INTO repositories (id,project_id,owner_id,visibility,lore_repository_id,provisioning_state) VALUES (?, 'p', ?, 'private', ?, 'active')`, id, grant.ActorID, native); err != nil {
			t.Fatal(err)
		}
	}
	const ownerJTI = "test-repo-owner"
	if _, err := db.Exec(`INSERT INTO lore_tokens VALUES (?, ?, ?, NULL, ?)`, grant.ActorID, ScopeReadWrite, grant.LeaseUntil.UTC().Format(time.RFC3339), ownerJTI); err != nil {
		t.Fatal(err)
	}
	var fixture runnerLeaseFixture
	fixture.grant.Store(&grant)
	addr := func() net.Listener {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	authListener := addr()
	authURL := "http://" + authListener.Addr().String()
	service, err := New(Options{Issuer: authURL, PublicURL: authURL, Users: SQLUserDirectory{DB: db},
		Repositories: SQLRepositoryAccess{DB: db},
		Tokens:       RepositoryTokenStore{DB: db, Personal: SQLTokenStore{DB: db}, RunnerCheckout: &fixture}})
	if err != nil {
		t.Fatal(err)
	}
	authServer := NewHTTPServer(authListener.Addr().String(), service)
	t.Cleanup(func() { _ = authServer.Close() })
	go func() { _ = authServer.Serve(authListener) }()
	s, err := startRunnerCheckoutServer(t, ctx, loreserver.Config{Binary: daemon, BindHost: "127.0.0.1",
		ExpectedVersion: loreserver.DefaultExpectedVersion, LogWriter: io.Discard,
		Auth: loreserver.AuthConfig{Issuers: []string{authURL}, Audience: []string{DefaultAudience},
			JWKSEndpoint: authURL + "/.well-known/jwks.json", AuthURL: authURL}}, testfixture.LoreLoopbackPorts)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	workDir := func(name string) string {
		path := filepath.Join(root, name)
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
		return path
	}
	ownerHome, runnerHome := workDir("owner"), workDir("runner")
	run := func(home, dir, token string, want bool, args ...string) {
		t.Helper()
		command := exec.CommandContext(ctx, lore, append([]string{"--auth-mode", "grpc"}, args...)...)
		command.Dir = dir
		command.Env = append(os.Environ(), "LORE_TOKEN="+token, "HOME="+home, "XDG_CONFIG_HOME="+filepath.Join(home, ".config"), "XDG_DATA_HOME="+filepath.Join(home, ".local", "share"))
		if out, err := command.CombinedOutput(); (err == nil) != want {
			if token != "" {
				out = []byte(strings.ReplaceAll(string(out), token, "[redacted]"))
			}
			t.Fatalf("stock Lore %v success must be %v: %v\n%s", args, want, err, out)
		}
	}
	remote := func(name string) string { return fmt.Sprintf("lore://%s/%s", s.GRPCAddress(), name) }
	login := func(home, target, token string, want bool) {
		t.Helper()
		run(home, root, token, want, "auth", "login", target, "--token-type", "api-key", "--auth-url", authURL, "--no-browser", "--non-interactive")
	}
	ownerToken, err := service.IssueForUser(grant.ActorID, "Alice", ownerJTI, ScopeReadWrite, grant.LeaseUntil)
	if err != nil {
		t.Fatal(err)
	}
	selected, foreign := remote("runner-checkout"), remote("runner-excluded")
	login(ownerHome, selected, ownerToken, true)
	for _, repo := range []struct{ url, id, work string }{{selected, grant.NativeID, workDir("checkout")}, {foreign, otherNative, workDir("excluded")}} {
		run(ownerHome, repo.work, "", true, "repository", "create", "--id", repo.id, repo.url)
		if err := os.WriteFile(filepath.Join(repo.work, "README.md"), []byte("native content\n"), 0600); err != nil {
			t.Fatal(err)
		}
		run(ownerHome, repo.work, "", true, "--repository", repo.work, "stage", "README.md")
		run(ownerHome, repo.work, "", true, "--repository", repo.work, "commit", "seed")
		run(ownerHome, repo.work, "", true, "--repository", repo.work, "push")
	}
	token, err := service.IssueRunnerCheckoutToken(ctx, grant.Lease)
	if err != nil {
		t.Fatal(err)
	}
	login(runnerHome, selected, token, true)
	clone := filepath.Join(root, "clone")
	run(runnerHome, root, "", true, "clone", selected, clone)
	if content, err := os.ReadFile(filepath.Join(clone, "README.md")); err != nil || string(content) != "native content\n" {
		t.Fatalf("checkout bytes: %q (%v)", content, err)
	}
	run(runnerHome, root, "", false, "clone", foreign, filepath.Join(root, "should-not-clone"))
	if err := os.WriteFile(filepath.Join(clone, "README.md"), []byte("must not push\n"), 0600); err != nil {
		t.Fatal(err)
	}
	run(runnerHome, clone, "", true, "--repository", clone, "stage", "README.md")
	run(runnerHome, clone, "", true, "--repository", clone, "commit", "unauthorized write")
	run(runnerHome, clone, "", false, "--repository", clone, "push")
	fixture.grant.Store(nil)
	login(workDir("retired"), selected, token, false)
}

// A probe cannot keep its sockets open across the stock subprocess's bind.
// Retry only fixture startup, and only when this child reports the observed
// HTTP address collision; never retry checkout, permissions or readiness errors.
func startRunnerCheckoutServer(t *testing.T, ctx context.Context, cfg loreserver.Config, ports func(testing.TB) (uint16, uint16)) (*loreserver.Supervisor, error) {
	t.Helper()
	for attempt := 1; ; attempt++ {
		cfg.PublicPort, cfg.HealthPort = ports(t)
		cfg.DataRoot = t.TempDir()
		s, err := loreserver.New(cfg)
		if err != nil {
			return nil, err
		}
		if err = s.Start(ctx); err == nil {
			t.Cleanup(func() {
				stopping, stop := context.WithTimeout(context.Background(), s.ShutdownTimeout())
				defer stop()
				if err := s.Stop(stopping); err != nil {
					t.Error(err)
				}
			})
			return s, nil
		}
		logs := strings.Join(s.Logs(30), "\n")
		// The stock diagnostic has no port. Its only HTTP listener in this
		// configuration is our health listener (not gRPC, QUIC or auth).
		const httpBind = "Endpoint returned error: Failed to start HTTP server: "
		collision := strings.Contains(logs, httpBind+"Address already in use (os error ") ||
			strings.Contains(logs, httpBind+"Only one usage of each socket address")
		if attempt >= 3 || ctx.Err() != nil || !collision {
			return nil, fmt.Errorf("start official server (attempt %d): %w\n%s", attempt, err, logs)
		}
		t.Logf("Lore health port %d was claimed before startup; selecting fresh fixture ports (attempt %d)", cfg.HealthPort, attempt)
	}
}

func TestOfficialRunnerCheckoutHealthPortCollision(t *testing.T) {
	daemon := os.Getenv("SOURCELAB_TEST_LORESERVER")
	if daemon == "" {
		t.Skip("set SOURCELAB_TEST_LORESERVER")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	// Reply to the readiness probe without impersonating a healthy Lore child.
	occupied := httptest.NewServer(http.NotFoundHandler())
	defer occupied.Close()
	attempts := 0
	cfg := loreserver.Config{Binary: daemon, BindHost: "127.0.0.1", LogWriter: io.Discard}
	s, err := startRunnerCheckoutServer(t, ctx, cfg, func(t testing.TB) (uint16, uint16) {
		attempts++
		public, health := testfixture.LoreLoopbackPorts(t)
		if attempts == 1 {
			health = uint16(occupied.Listener.Addr().(*net.TCPAddr).Port)
		}
		return public, health
	})
	if err != nil {
		t.Fatal(err)
	}
	if attempts < 2 || !s.Status().Ready {
		t.Fatalf("attempts=%d, ready=%v; want collision recovery and a ready child", attempts, s.Status().Ready)
	}
}

func TestRunnerCheckoutStartupDoesNotRetryMissingBinary(t *testing.T) {
	attempts := 0
	cfg := loreserver.Config{Binary: filepath.Join(t.TempDir(), "missing-loreserver"), BindHost: "127.0.0.1", LogWriter: io.Discard}
	_, err := startRunnerCheckoutServer(t, t.Context(), cfg, func(t testing.TB) (uint16, uint16) {
		attempts++
		return testfixture.LoreLoopbackPorts(t)
	})
	if err == nil || attempts != 1 {
		t.Fatalf("missing binary: attempts=%d, err=%v; want one failed start", attempts, err)
	}
}
