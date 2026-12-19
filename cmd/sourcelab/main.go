// Command sourcelab runs the Go backend under development.
//
// It exposes the same top-level commands as the Rust baseline:
//
//	sourcelab serve        Start the HTTP server (default)
//	sourcelab migrate      Apply database migrations
//	sourcelab healthcheck  Probe a running server's /health endpoint
//	sourcelab backup       Archive the database and repository storage
//	sourcelab restore      Verify and restore an archive
//	sourcelab verify       Verify an archive without restoring it
package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"database/sql"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/Open-VCS/SourceLab/internal/adminapi"
	"github.com/Open-VCS/SourceLab/internal/apidocs"
	"github.com/Open-VCS/SourceLab/internal/authapi"
	"github.com/Open-VCS/SourceLab/internal/codesearch"
	"github.com/Open-VCS/SourceLab/internal/deviceapi"
	"github.com/Open-VCS/SourceLab/internal/httpjson"
	"github.com/Open-VCS/SourceLab/internal/instance"
	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/instanceusage"
	"github.com/Open-VCS/SourceLab/internal/issueapi"
	"github.com/Open-VCS/SourceLab/internal/lore"
	"github.com/Open-VCS/SourceLab/internal/loreauth"
	"github.com/Open-VCS/SourceLab/internal/loreserver"
	"github.com/Open-VCS/SourceLab/internal/markdownembed"
	"github.com/Open-VCS/SourceLab/internal/metrics"
	"github.com/Open-VCS/SourceLab/internal/mirrorbridge"
	"github.com/Open-VCS/SourceLab/internal/mirrorconfig"
	"github.com/Open-VCS/SourceLab/internal/mirrorjob"
	"github.com/Open-VCS/SourceLab/internal/nativepush"
	"github.com/Open-VCS/SourceLab/internal/overviewtraffic"
	"github.com/Open-VCS/SourceLab/internal/packageblob"
	"github.com/Open-VCS/SourceLab/internal/previewplugins"
	"github.com/Open-VCS/SourceLab/internal/projectapi"
	"github.com/Open-VCS/SourceLab/internal/repoapi"
	"github.com/Open-VCS/SourceLab/internal/repositoryhook"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/Open-VCS/SourceLab/internal/teamprofile"
	"github.com/Open-VCS/SourceLab/internal/workaccess"
	"github.com/Open-VCS/SourceLab/internal/workdirectory"
	"github.com/Open-VCS/SourceLab/internal/workfeed"
	"github.com/Open-VCS/SourceLab/internal/workmail"
	"github.com/Open-VCS/SourceLab/internal/workqueue"
)

const (
	defaultDatabaseURL = store.DefaultDatabaseURL
	defaultBindAddress = instanceconfig.DefaultBindAddress
	defaultRepoRoot    = instanceconfig.DefaultRepositoryRoot
)

var (
	// Distribution builds set these together with the OCI image labels.
	version  = "0.1.0-dev"
	revision = "unknown"

	errUsage     = errors.New("usage")
	errUnhealthy = errors.New("unhealthy")
)

// config mirrors the Rust baseline's ServerConfig/DatabaseConfig inputs while
// accepting both the Go-rewrite environment names and the original names.
type config struct {
	configuration            *instanceconfig.Manager
	configurationPath        string
	databaseMigrationTimeout time.Duration

	bindAddress    string
	databaseURL    string
	webDir         string
	repoRoot       string
	packageRoot    string
	packageS3      packageblob.S3Config
	ciArtifactS3   packageblob.S3Config
	packageMaxFile int64
	packageMaxRepo int64
	packageTimeout time.Duration
	loreBinary     string

	publicURL          string
	loreServerBinary   string
	loreDataRoot       string
	lorePublicURL      string
	loreOIDCClientID   string
	loreSigningKeyFile string
	loreSigningKeyPEM  string
	loreJWTSecret      string
	loreAudience       []string
}

func firstEnv(fallback string, names ...string) string {
	for _, name := range names {
		if value := os.Getenv(name); value != "" {
			return value
		}
	}
	return fallback
}

// processReadiness is the subset of a supervised Lore process /ready needs.
type processReadiness interface {
	Ready(context.Context) error
	Status() loreserver.Status
	GRPCAddress() string
}

// serviceState carries lifecycle state shared by the HTTP readiness surface and
// the supervisor loop.
type serviceState struct {
	process      processReadiness
	metrics      *metrics.Metrics
	usage        *instanceusage.Sampler
	shuttingDown atomic.Bool
	sharedPort   uint16
}

// loreReadiness requires the completed startup state in addition to a live
// probe. The supervisor also uses its probe while starting, and an in-flight
// probe can otherwise succeed after the service has begun shutting down.
func (s *serviceState) loreReadiness(ctx context.Context) (string, error) {
	if _, err := s.readyLoreStatus(); err != nil {
		return "", err
	}
	probeErr := s.process.Ready(ctx)
	status, err := s.readyLoreStatus()
	if err != nil {
		return "", err
	}
	if probeErr != nil {
		return "", probeErr
	}
	detail := fmt.Sprintf("version=%s grpc=%s", status.Version, s.process.GRPCAddress())
	if s.sharedPort != 0 {
		detail += fmt.Sprintf(" shared_tcp=%d", s.sharedPort)
	}
	return detail, nil
}

func (s *serviceState) readyLoreStatus() (loreserver.Status, error) {
	if s.shuttingDown.Load() {
		return loreserver.Status{}, errors.New("shutting down")
	}
	if s.process == nil {
		return loreserver.Status{}, errors.New("not configured")
	}
	status := s.process.Status()
	if !status.Ready {
		return status, fmt.Errorf("loreserver: not ready (state %s)", status.State)
	}
	return status, nil
}

func routes(cli lore.CLI, db *sql.DB, webDir string) *http.ServeMux {
	return routesWithState(cli, db, webDir, nil)
}

func routesWithState(_ lore.CLI, db *sql.DB, webDir string, state *serviceState, managers ...*instanceconfig.Manager) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		httpjson.WriteJSON(w, http.StatusOK, map[string]string{"status": "healthy", "version": version, "revision": revision})
	})
	web := os.DirFS(".")
	if webDir != "" {
		web = os.DirFS(webDir)
	}
	files := http.FileServerFS(web)
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/")
		if name == "api" || strings.HasPrefix(name, "api/") || strings.HasPrefix(name, "api-docs") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Security-Policy", markdownembed.FramePolicy)
		if name == "isolated-glb.html" {
			w.Header().Set("Cache-Control", "private, no-store")
			if len(managers) == 0 || !instanceconfig.PreviewPluginEnabled(managers[0], previewplugins.ForSurface(previewplugins.GLBGeometry)) {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Security-Policy", "sandbox allow-scripts; frame-ancestors 'self'")
			w.Header().Set("Referrer-Policy", "no-referrer")
			w.Header().Set("X-Content-Type-Options", "nosniff")
		}
		if name == "unreal-metadata-worker.js" || name == "unreal-metadata.wasm" {
			w.Header().Set("Cache-Control", "private, no-store")
			if len(managers) == 0 || !instanceconfig.PreviewPluginEnabled(managers[0], previewplugins.Unreal) {
				http.NotFound(w, r)
				return
			}
			// The worker accepts transferred bytes only. Scope permission
			// for WASM execution to this isolated worker, never the app.
			w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'wasm-unsafe-eval'; connect-src 'none'; worker-src 'none'")
			w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			if name == "unreal-metadata.wasm" {
				w.Header().Set("Content-Type", "application/wasm")
			} else {
				w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
			}
			files.ServeHTTP(w, r)
			return
		}
		if webDir == "" {
			// API-only mode: send browsers to the configured UI instead of a
			// bare 404. A same-origin public URL would loop, so only redirect
			// when the host actually differs.
			if target := uiRedirectTarget(r, managers...); target != "" {
				http.Redirect(w, r, target, http.StatusTemporaryRedirect)
				return
			}
			http.Error(w, "frontend assets not configured", http.StatusNotFound)
			return
		}

		if f, err := web.Open(name); err == nil {
			_ = f.Close()
			files.ServeHTTP(w, r)
			return
		}
		_, profileRepo := teamprofile.RequiredVisibility(r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:])
		if strings.HasPrefix(name, "_app/") || (!profileRepo && strings.Contains(r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:], ".")) {
			http.NotFound(w, r)
			return
		}
		if _, err := web.Open("index.html"); err != nil {
			http.Error(w, "frontend is not built; run npm --prefix apps/web run build", http.StatusServiceUnavailable)
			return
		}
		http.ServeFileFS(w, r, web, "index.html")
	})
	mux.HandleFunc("GET /ready", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		// Match the baseline readiness contract: one database component with
		// the backend named in its message.
		component := map[string]string{
			"name":    "database",
			"status":  "ready",
			"message": "backend=" + databaseBackend(db),
		}
		components := []map[string]string{component}
		status, code := "healthy", http.StatusOK
		databaseReady := db != nil && db.PingContext(ctx) == nil
		if !databaseReady {
			component["status"] = "not_ready"
			status, code = "unhealthy", http.StatusServiceUnavailable
		}
		if state != nil {
			message, err := state.loreReadiness(ctx)
			loreComponent := map[string]string{"name": "lore", "status": "ready", "message": message}
			if err != nil {
				loreComponent["status"] = "not_ready"
				loreComponent["message"] = err.Error()
				status, code = "unhealthy", http.StatusServiceUnavailable
			}
			if state.metrics != nil {
				state.metrics.ObserveDatabase(databaseReady)
				state.metrics.ObserveLore(loreComponent["status"] == "ready")
			}
			components = append(components, loreComponent)
		}
		httpjson.WriteJSON(w, code, map[string]any{
			"status":     status,
			"version":    version,
			"revision":   revision,
			"components": components,
		})
	})
	return mux
}

// uiRedirectTarget returns the browser UI URL for API-only mode, or "" when
// no distinct public URL is configured. Redirecting to the same origin would
// loop, so only a different host qualifies.
func uiRedirectTarget(r *http.Request, managers ...*instanceconfig.Manager) string {
	var manager *instanceconfig.Manager
	if len(managers) != 0 {
		manager = managers[0]
	}
	publicURL := lookupRuntimeSetting(manager, "server.public_url", "", "SOURCELAB_PUBLIC_URL")
	if publicURL == "" {
		return ""
	}
	parsed, err := url.Parse(publicURL)
	if err != nil || parsed.Host == "" || parsed.Host == r.Host {
		return ""
	}
	return strings.TrimRight(publicURL, "/") + r.URL.RequestURI()
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout, os.Stderr); err != nil {
		switch {
		case errors.Is(err, errUsage):
			fmt.Fprintln(os.Stderr, "Usage: sourcelab <serve|migrate|healthcheck|backup|restore|verify|scheduled-backup|probe-package-s3|config-example>")
			os.Exit(1)
		case errors.Is(err, errUnhealthy):
			os.Exit(1)
		default:
			log.Fatal(err)
		}
	}
}

// run dispatches the CLI. With no arguments it behaves like `serve`, matching
// the baseline and the container's default command.
func run(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	command := "serve"
	if len(args) > 0 {
		command = args[0]
	}

	switch command {
	case nativepush.Command:
		return nativepush.Send(args[1:])
	case "verify":
		return cmdVerify(ctx, args[1:], stdout)
	case "probe-package-s3":
		return cmdProbePackageS3(ctx, args[1:], stdout)
	case "config-example":
		if len(args) > 2 || (len(args) == 2 && args[1] != "--container") {
			return fmt.Errorf("%w: config-example accepts only --container", errUsage)
		}
		var example []byte
		var err error
		if len(args) == 2 {
			example, err = instanceconfig.ContainerExample()
		} else {
			example, err = instanceconfig.Example()
		}
		if err != nil {
			return err
		}
		_, err = stdout.Write(example)
		return err
	case "serve", "migrate", "healthcheck", "backup", "restore", "scheduled-backup":
	default:
		return fmt.Errorf("%w: unknown command %q", errUsage, command)
	}
	cfg, err := loadPersistentConfig()
	if err != nil {
		if os.Getenv("SOURCELAB_CONTAINER_DEFAULTS") == "1" && errors.Is(err, os.ErrPermission) {
			return fmt.Errorf("instance configuration: container UID %d/GID %d cannot access the mounted configuration; check access for this mapped identity (no ownership or data was changed): %w", os.Geteuid(), os.Getegid(), err)
		}
		return fmt.Errorf("instance configuration: %w", err)
	}
	switch command {
	case "serve":
		return serve(ctx, cfg, serveOptions{stdout: stdout, stderr: stderr})
	case "migrate":
		return cmdMigrate(ctx, cfg)
	case "healthcheck":
		if len(args) > 2 || (len(args) == 2 && args[1] != "--ready") {
			return fmt.Errorf("%w: healthcheck accepts only --ready", errUsage)
		}
		return cmdHealthcheck(ctx, cfg, stdout, stderr, len(args) == 2)
	case "scheduled-backup":
		return cmdScheduledBackup(ctx, cfg, args[1:], stdout)
	case "backup":
		return cmdBackup(ctx, cfg, args[1:], stdout, stderr)
	case "restore":
		return cmdRestore(ctx, cfg, args[1:], stdout, stderr)
	default:
		return fmt.Errorf("%w: unknown command %q", errUsage, command)
	}
}

type serveOptions struct {
	stdout   io.Writer
	stderr   io.Writer
	listener net.Listener
}

// watchMirrorManifest stores an immutable generation. Unreadable or invalid
// operator files revoke all manifest-managed peers until corrected, without
// touching separately stored browser-managed mirrors.
func watchMirrorManifest(ctx context.Context, configPath string, selection func() string, stderr io.Writer, interval time.Duration) (func() *mirrorconfig.Config, func()) {
	type generation struct {
		file   string
		config *mirrorconfig.Config
	}
	var active atomic.Pointer[generation]
	var mu sync.Mutex
	var previousWarning string
	refresh := func(force bool) *generation {
		mu.Lock()
		defer mu.Unlock()
		file := selection()
		if current := active.Load(); current != nil && !force && file == current.file {
			return current
		}
		next := &generation{file: file}
		var warning string
		if file != "" {
			var err error
			next.config, err = mirrorconfig.LoadSelection(configPath, file)
			if err != nil {
				warning = err.Error() // mirrorconfig errors omit raw input and paths.
			}
		}
		active.Store(next)
		if warning != "" && warning != previousWarning {
			fmt.Fprintln(stderr, "sourcelab: WARNING: operator repository mirror peers unavailable:", warning)
		}
		previousWarning = warning
		return next
	}
	refresh(true)
	watchCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-watchCtx.Done():
				return
			case <-ticker.C:
				refresh(true)
			}
		}
	}()
	return func() *mirrorconfig.Config {
			current := active.Load()
			if current.file != selection() {
				return refresh(false).config
			}
			return current.config
		}, func() {
			cancel()
			<-done
		}
}

// prepareMirrorWorkspace prefers the repository volume, but outside both
// backup roots. A private per-process directory avoids sharing workspaces with
// other instances and can be removed after the worker has drained.
func prepareMirrorWorkspace(repoRoot, loreRoot string) string {
	var roots []string
	for _, raw := range []string{repoRoot, loreRoot} {
		if raw == "" {
			continue
		}
		absolute, err := filepath.Abs(raw)
		if err != nil {
			return ""
		}
		roots = append(roots, canonicalMirrorPath(absolute))
	}
	var candidates []string
	if repoRoot != "" && len(roots) > 0 {
		candidates = append(candidates, filepath.Dir(roots[0]))
	}
	candidates = append(candidates, os.TempDir())
	for _, parent := range candidates {
		absolute, err := filepath.Abs(parent)
		if err != nil {
			continue
		}
		parent = canonicalMirrorPath(absolute)
		// Construct/create only a single private directory inside the
		// pre-existing parent. Never create any root or placeholder files.
		collision := false
		for _, root := range roots {
			rel, err := filepath.Rel(root, parent)
			if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				collision = true
				break
			}
		}
		if !collision {
			if path, err := os.MkdirTemp(parent, ".sourcelab-mirror-"); err == nil {
				return path
			}
		}
	}
	return ""
}

func canonicalMirrorPath(path string) string {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	parent := filepath.Dir(path)
	if parent == path {
		return path
	}
	return filepath.Join(canonicalMirrorPath(parent), filepath.Base(path))
}

func cmdServe(ctx context.Context, cfg config) error {
	return serve(ctx, cfg, serveOptions{stdout: os.Stdout, stderr: os.Stderr})
}

func serve(ctx context.Context, cfg config, opts serveOptions) (retErr error) {
	if opts.stdout == nil {
		opts.stdout = os.Stdout
	}
	if opts.stderr == nil {
		opts.stderr = os.Stderr
	}
	unlockBackup, err := lockServingBackup(cfg)
	if err != nil {
		return fmt.Errorf("scheduled backup service lock: %w", err)
	}
	defer unlockBackup()
	db, err := openMigratedDatabase(ctx, cfg)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := db.Close(); retErr == nil && closeErr != nil {
			retErr = closeErr
		}
	}()
	cfg, err = reconcileConfiguration(ctx, db, cfg, opts.stderr)
	if err != nil {
		return err
	}
	registryIssuer, err := openRegistryIssuer(db, cfg.configuration)
	if err != nil {
		return fmt.Errorf("OCI registry: %w", err)
	}
	var registryRealm http.Handler
	if registryIssuer != nil {
		registryRealm, err = registryTokenRealm(registryIssuer, db, cfg.configuration)
		if err != nil {
			return fmt.Errorf("OCI registry token exchange: %w", err)
		}
	}
	var cleanPackages func(context.Context) error
	packages, err := openPackageStore(ctx, db, cfg)
	if err != nil {
		return err
	}
	if packages != nil {
		defer func() {
			if closeErr := packages.Close(); retErr == nil && closeErr != nil {
				retErr = closeErr
			}
		}()
	}
	remotePackages, err := openRemotePackageStore(ctx, db, cfg)
	if err != nil {
		return err
	}
	remoteCIArtifacts, err := openRemoteCIArtifactStore(ctx, db, cfg.ciArtifactS3)
	if err != nil {
		return err
	}
	stopReload := listenConfigurationReload(ctx, cfg.configuration, opts.stderr)
	defer stopReload()
	cli, err := lore.Open(cfg.loreBinary)
	if err != nil {
		return err
	}

	mirrorConfigPath := cfg.configurationPath
	if cfg.configuration != nil {
		mirrorConfigPath = cfg.configuration.Path()
	}
	mirrorManifest, stopMirrorManifest := watchMirrorManifest(ctx, mirrorConfigPath, func() string {
		return lookupRuntimeSetting(cfg.configuration, "mirroring.peer_manifest", "", "SOURCELAB_MIRROR_PEER_MANIFEST")
	}, opts.stderr, 5*time.Second)
	defer stopMirrorManifest()
	mirrorWorkspace := prepareMirrorWorkspace(cfg.repoRoot, cfg.loreDataRoot)
	if mirrorWorkspace == "" {
		fmt.Fprintln(opts.stderr, "sourcelab: WARNING: unable to prepare private repository mirror scratch storage")
	} else {
		defer os.RemoveAll(mirrorWorkspace)
	}
	var mirrorRunner mirrorjob.Runner

	listener := opts.listener
	if listener == nil {
		listener, err = net.Listen("tcp", cfg.bindAddress)
		if err != nil {
			return err
		}
	}
	defer func() { _ = listener.Close() }()

	internalBase := dialableBaseURL(listener.Addr())
	endpoints, endpointWarnings, err := resolveLoreEndpoints(cfg.publicURL, internalBase, cfg.configuration)
	if err != nil {
		return err
	}
	for _, warning := range endpointWarnings {
		fmt.Fprintf(opts.stderr, "sourcelab: WARNING: %s\n", warning)
	}

	signingKeyPEM, err := loadSigningKey(cfg)
	if err != nil {
		return err
	}
	if cfg.loreJWTSecret == "" {
		cfg.loreJWTSecret = authapi.TemporaryLoreJWTSecret()
	}
	runnerCheckout := new(runnerCheckoutResolver)
	credentials := newManagedTokenStore(managedTokenStoreOptions{
		Persistent:    loreauth.RepositoryTokenStore{DB: db, Personal: loreauth.SQLTokenStore{DB: db}, RunnerCheckout: runnerCheckout},
		Issuer:        endpoints.Signing,
		Audience:      cfg.loreAudience,
		PublicURL:     cfg.publicURL,
		LorePublicURL: cfg.lorePublicURL,
	})
	policyDB, err := store.OpenGORMFromDB(db)
	if err != nil {
		return fmt.Errorf("configure repository creation policy: %w", err)
	}
	authService, err := loreauth.New(loreauth.Options{
		Issuer:        endpoints.Signing,
		Audience:      cfg.loreAudience,
		SigningKeyPEM: signingKeyPEM,
		LegacySecret:  cfg.loreJWTSecret,
		Tokens:        credentials,
		Users:         loreauth.SQLUserDirectory{DB: db},
		Repositories:  loreauth.SQLRepositoryAccess{DB: db, IncludeWikiPermissions: true},
		CanCreateRepository: func(ctx context.Context, user string) (bool, error) {
			return instance.CanCreate(ctx, policyDB, cfg.configuration, instanceconfig.AllowUserRepositoryCreationKey, user)
		},
		Devices:                  loreauth.SQLDeviceStore{DB: db},
		ReadOnly:                 cfg.configuration.ReadOnlyMode(),
		DeviceApprovalAllowed:    cfg.configuration.LoreDeviceApprovalAllowed,
		DeviceCredentialLifetime: cfg.configuration.LoreDeviceCredentialLifetime,
		OIDCClientID:             cfg.loreOIDCClientID,
		PublicURL:                cfg.publicURL,
		LorePublicURL:            cfg.lorePublicURL,
		DiscoveryIssuer:          endpoints.Discovery,
	})
	if err != nil {
		return fmt.Errorf("configure Lore auth service: %w", err)
	}
	credentials.setSigner(authService.Signer())
	// UI-issued Lore tokens must verify against the same JWKS stock Lore uses.
	authapi.SetLoreTokenIssuer(func(userID, username, jti, scopes string, expiresAt time.Time) (string, error) {
		return authService.IssueForUser(userID, username, jti, scopes, expiresAt)
	})

	loreConfig, err := supervisorConfig(cfg, authService, endpoints, opts.stderr)
	if err != nil {
		return err
	}
	var sharedConfig *instanceconfig.LoreSharedPortConfig
	if cfg.configuration != nil {
		sharedConfig, err = instanceconfig.LoreSharedPort(cfg.configuration.Values())
		if err != nil {
			return err
		}
	}
	internalAuth, err := startInternalAuthWithSharedPort(loreConfig.DataRoot, endpoints, authService, cfg.configuration, sharedConfig)
	if err != nil {
		return err
	}
	if internalAuth != nil {
		defer internalAuth.Close()
		loreConfig.AuthEnvironment = internalAuth.env
	}
	sharedPort, err := startSharedLorePort(sharedConfig, cfg.configuration, &loreConfig, authService)
	if err != nil {
		return err
	}
	if sharedPort != nil {
		defer sharedPort.Close()
	}
	// Install the generated transport CA for in-process CLI subprocesses as
	// soon as the supervisor prepares it. Waiting until Start returns leaves a
	// window where /ready (or an early API request) can provision a repository
	// against a lores:// listener before the CA is trusted.
	loreConfig.OnTransportTLS = func(rootCAFile string, generated bool) {
		if generated {
			lore.TrustCA(rootCAFile)
		}
	}
	var notifyNative func(context.Context, string, string)
	consumersReady := make(chan struct{})
	bridge := managedPostPush(ctx, &loreConfig, cfg.configuration.ReadOnlyMode(), opts.stderr, func(ctx context.Context, repo, branch string) {
		select {
		case <-consumersReady:
			notifyNative(ctx, repo, branch)
		default: // No consumer or managed child yet. The regular pollers recover.
		}
	})
	var notifyCode func(context.Context, string, string)
	var bindCode func(func(context.Context, string, string))
	if bridge != nil {
		defer bridge.Close()
		bindCode = func(handler func(context.Context, string, string)) { notifyCode = handler }
	}
	supervisor, err := loreserver.New(loreConfig)
	if err != nil {
		return err
	}
	scrapeMetrics, stopMetrics, err := metrics.Start(
		lookupRuntimeSetting(cfg.configuration, "metrics.bind_address", "", "SOURCELAB_METRICS_BIND_ADDRESS"),
		func() string {
			return lookupRuntimeSetting(cfg.configuration, "metrics.bearer_token", "", "SOURCELAB_METRICS_TOKEN")
		},
	)
	if err != nil {
		return fmt.Errorf("start Prometheus metrics: %w", err)
	}
	defer stopMetrics()
	usageCtx, stopUsage := context.WithCancel(ctx)
	defer stopUsage()
	state := &serviceState{process: supervisor, metrics: scrapeMetrics, usage: instanceusage.Start(usageCtx, cfg.loreDataRoot)}
	if sharedConfig != nil {
		state.sharedPort = sharedConfig.PublicPort
	}
	remoteScheme := "lore"
	if supervisor.TLSConfigured() {
		remoteScheme = "lores"
	}
	managedRemoteBase := remoteScheme + "://" + supervisor.GRPCAddress()
	var managedWorkspaceRemote *lore.ManagedWorkspaceRemote
	if sharedConfig != nil {
		// The native CLI uses QUIC for storage and expects TCP and UDP on
		// the same authority. Use the locally mapped, certificate-bearing
		// hostname and enter the same router as external clients.
		managedRemoteBase = strings.TrimRight(cfg.lorePublicURL, "/")
		managedWorkspaceRemote = lore.NewManagedWorkspaceRemote(cfg.repoRoot, managedRemoteBase)
	}
	var hookWorker *repositoryhook.Service
	var runMerges func(context.Context, func())
	var runCI func(context.Context)
	var runRepositoryUsage func(context.Context)
	var stopCommitActivity func(context.Context) error
	searchContext, stopSearch := context.WithCancel(ctx)
	defer stopSearch()
	searchWorker, searchErr := codesearch.New(searchContext)
	if searchErr != nil {
		fmt.Fprintln(opts.stderr, "sourcelab: code search unavailable (SQLite FTS5 trigram support is required)")
	}
	var trafficIDs []string
	if cfg.configuration != nil {
		trafficIDs, _ = cfg.configuration.Value(instanceconfig.OverviewTrafficRepositoriesKey).([]string)
	}
	traffic := overviewtraffic.New(trafficIDs, cfg.configuration.ReadOnlyMode())
	app := applicationWithRepoOptions(cli, db, cfg.webDir, cfg.repoRoot, state, repoapi.Options{
		ServiceContext:            ctx,
		SetCommitActivityShutdown: func(stop func(context.Context) error) { stopCommitActivity = stop },

		OverviewTraffic:          traffic,
		CodeSearch:               searchWorker,
		RegistryIssuer:           registryIssuer,
		Root:                     cfg.repoRoot,
		PackageBlobs:             packages,
		PackageS3:                remotePackages,
		CIArtifactS3:             remoteCIArtifacts,
		PackageMaxFile:           cfg.packageMaxFile,
		PackageMaxRepo:           cfg.packageMaxRepo,
		PackageTimeout:           cfg.packageTimeout,
		SetPackageCleanup:        func(clean func(context.Context) error) { cleanPackages = clean },
		MirrorManifest:           mirrorManifest,
		MirrorWorkspace:          mirrorWorkspace,
		MirrorSecretKey:          signingKeyPEM,
		MirrorBinary:             cli.BinaryPath(),
		SetWebhookWorker:         func(w *repositoryhook.Service) { hookWorker = w },
		ManagedPublicCode:        loreConfig.ExpectedVersion == "" || loreConfig.ExpectedVersion == loreserver.DefaultExpectedVersion,
		SetNativePushHandler:     bindCode,
		NativePushAvailable:      bridge.Available,
		SetMergeWorker:           func(run func(context.Context, func())) { runMerges = run },
		SetCIWorker:              func(run func(context.Context)) { runCI = run },
		SetRepositoryUsageWorker: func(run func(context.Context)) { runRepositoryUsage = run },
		SetMirrorRunner:          func(r mirrorjob.Runner) { mirrorRunner = r },
		RemoteBaseURL:            managedRemoteBase,
		ManagedWorkspaceRemote:   managedWorkspaceRemote,
		PublicRemoteBaseURL:      cfg.lorePublicURL,
		Tokens:                   credentials,
		IssueRepositoryToken:     authService.IssueRepositoryToken,
		IssueRunnerCheckoutToken: authService.IssueRunnerCheckoutToken,
		SetRunnerCheckoutLookup:  runnerCheckout.bind,
	}, cfg.configuration)
	// Capture the initialized scheduler by value before any operational log
	// callbacks are attached and publish consumers before permitting pushes.
	notifyMirror := mirrorRunner.NotifyNativePush
	notifyNative = func(ctx context.Context, repo, branch string) {
		if notifyCode != nil {
			notifyCode(ctx, repo, branch)
		}
		hookWorker.NotifyNativePush(ctx, repo, branch)
		notifyMirror(ctx, repo, branch)
	}
	close(consumersReady)
	closeCommitActivity := func() error {
		stop := stopCommitActivity
		stopCommitActivity = nil
		if stop == nil {
			return nil
		}
		drain, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := stop(drain); err != nil {
			return fmt.Errorf("stop repository commit activity: %w", err)
		}
		return nil
	}
	defer func() {
		if err := closeCommitActivity(); err != nil {
			retErr = errors.Join(retErr, err)
		}
	}()
	mux := http.NewServeMux()
	mux.HandleFunc(metrics.Path, http.NotFound)
	devices := http.NewServeMux()
	deviceapi.Register(devices, db, authService, cfg.configuration)
	browserDevices := authenticationGate(db, cfg.configuration)(devices)
	mux.Handle(deviceapi.BrowserPath, browserDevices)
	mux.Handle(deviceapi.BrowserPath+"/", browserDevices)
	mux.Handle("/", app)
	if registryRealm != nil {
		mux.Handle(registryTokenPath, registryRealm)
	}
	mountLoreAuth(mux, authService)

	// The auth listener must be live before the child starts: lore fetches the
	// JWKS and calls UrcAuthApi during startup.
	var mainHandler http.Handler = state.usage.WrapHTTP(mux)
	if scrapeMetrics != nil {
		mainHandler = scrapeMetrics.WrapHTTP(mainHandler)
	}
	server := loreauth.NewHTTPServer(listener.Addr().String(), mainHandler)
	serveErr := make(chan error, 1)
	go func() {
		err := server.Serve(listener)
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		serveErr <- err
	}()

	events := newOperationalLog(cfg, opts.stderr)
	if err := supervisor.Start(ctx); err != nil {
		state.shuttingDown.Store(true)
		activityErr := closeCommitActivity()
		_ = shutdownHTTP(server)
		<-serveErr
		// A caller-initiated shutdown during startup is a clean stop, not a
		// deployment failure. Readiness timeouts and real child failures still
		// propagate because they do not wrap context.Canceled.
		if errors.Is(err, context.Canceled) {
			return activityErr
		}
		events.loreStartFailed(err)
		if activityErr != nil {
			return errors.Join(err, activityErr)
		}
		return err
	}
	events.loreReady(supervisor.TLSEnabled())
	if sharedPort != nil {
		events.sharedLoreReady(sharedConfig.PublicPort)
	}
	defer func() { events.stopped(retErr) }()

	stopConfigAuditCleanup := startConfigurationAuditCleanup(ctx, policyDB, cfg.configuration, opts.stderr)
	defer stopConfigAuditCleanup()
	stopRepositoryAuditCleanup := startRepositoryAuditCleanup(ctx, policyDB, cfg.configuration, opts.stderr)
	defer stopRepositoryAuditCleanup()

	if trendStore, err := store.OpenGORMFromDB(db); err == nil {
		trendsDone := make(chan struct{})
		go func() {
			defer close(trendsDone)
			instanceusage.RunTrends(usageCtx, trendStore, events.usageTrendUnavailable)
		}()
		defer func() { stopUsage(); <-trendsDone }()
	} else {
		events.usageTrendUnavailable()
	}

	readOnly := cfg.configuration.ReadOnlyMode()
	if !readOnly {
		stopPackageCleanup := startPackageCleanup(ctx, cleanPackages, opts.stderr)
		defer stopPackageCleanup()
		if orm, err := store.OpenGORMFromDB(db); err == nil {
			stopTraffic := startPeriodicMaintenance(ctx, traffic.Interval(), 10*time.Second, func(ctx context.Context) error {
				return traffic.Flush(ctx, orm, time.Now())
			}, func() {
				fmt.Fprintln(opts.stderr, "sourcelab: overview traffic flush did not complete")
			})
			defer stopTraffic()
		}
	}
	stopBackupScheduler := startScheduledBackups(ctx, cfg, opts.stderr)
	defer stopBackupScheduler()
	stopDatabaseBackupScheduler := startIndependentDatabaseBackups(ctx, cfg, opts.stderr)
	defer stopDatabaseBackupScheduler()

	mirrorCtx, cancelMirror := context.WithCancel(ctx)
	mirrorDone := make(chan struct{})
	if !readOnly && mirrorRunner.DB != nil {
		mirrorRunner.ReportFailure = func(_, status string, stage mirrorbridge.LoreStageDiagnostic) {
			events.mirrorFailed(status, stage)
		}
		go func() {
			defer close(mirrorDone)
			mirrorRunner.Run(mirrorCtx, func(error) {
				events.workerUnavailable(true)
			})
		}()
	} else {
		close(mirrorDone)
	}
	stopMirror := func() { cancelMirror(); <-mirrorDone }
	defer stopMirror()
	webhookCtx, cancelWebhook := context.WithCancel(ctx)
	defer cancelWebhook()
	if !readOnly {
		webhookDone := make(chan struct{})
		go func() {
			defer close(webhookDone)
			hookWorker.Run(webhookCtx, func() {
				events.workerUnavailable(false)
			})
		}()
		defer func() { cancelWebhook(); <-webhookDone }()
		if mailDB, err := store.OpenGORMFromDB(db); err == nil {
			mailDone := make(chan struct{})
			go func() {
				defer close(mailDone)
				workmail.NewWorker(mailDB, cfg.configuration).Run(webhookCtx, events.workEmailQueueUnavailable)
			}()
			defer func() { cancelWebhook(); <-mailDone }()
		} else {
			events.workEmailQueueUnavailable()
		}
		branchHookDone := make(chan struct{})
		go func() {
			defer close(branchHookDone)
			hookWorker.RunBranchObserver(webhookCtx, events.branchObservationUnavailable)
		}()
		defer func() { cancelWebhook(); <-branchHookDone }()
		if runCI != nil {
			ciDone := make(chan struct{})
			go func() { defer close(ciDone); runCI(webhookCtx) }()
			defer func() { cancelWebhook(); <-ciDone }()
		}
	}
	if runRepositoryUsage != nil {
		usageDone := make(chan struct{})
		go func() { defer close(usageDone); runRepositoryUsage(webhookCtx) }()
		defer func() { cancelWebhook(); <-usageDone }()
	}
	if !readOnly && runMerges != nil {
		mergeDone := make(chan struct{})
		go func() { defer close(mergeDone); runMerges(webhookCtx, events.mergeQueueUnavailable) }()
		defer func() { cancelWebhook(); <-mergeDone }()
	}

	var runErr error
	var internalErr <-chan error
	if internalAuth != nil {
		internalErr = internalAuth.done
	}
	var sharedAuthErr, sharedRouterErr <-chan error
	if sharedPort != nil {
		sharedAuthErr, sharedRouterErr = sharedPort.done, sharedPort.router.Done()
	}
	serverStopped := false
	select {
	case err := <-serveErr:
		serverStopped = true
		if err != nil {
			runErr = fmt.Errorf("serve HTTP: %w", err)
		}
	case <-ctx.Done():
	case err := <-internalErr:
		runErr = fmt.Errorf("serve internal auth HTTPS: %w", err)
	case err := <-sharedAuthErr:
		runErr = fmt.Errorf("serve shared-port auth HTTPS: %w", err)
	case err := <-sharedRouterErr:
		runErr = fmt.Errorf("serve shared-port Lore TCP router: %w", err)
	case <-supervisor.Done():
		runErr = fmt.Errorf("Lore child exited unexpectedly: %w", supervisor.Err())
	}

	state.shuttingDown.Store(true)
	if err := closeCommitActivity(); err != nil {
		runErr = errors.Join(runErr, err)
	}
	stopMirror()
	stopCtx, cancel := context.WithTimeout(context.Background(), supervisor.ShutdownTimeout())
	stopErr := supervisor.Stop(stopCtx)
	cancel()
	if sharedPort != nil {
		sharedPort.Shutdown()
	}
	// Keep the auth listener and database alive until the child has finished
	// draining; only then stop accepting HTTP requests.
	if err := shutdownHTTP(server); err != nil && runErr == nil {
		runErr = err
	}
	if !serverStopped {
		<-serveErr
	}
	if stopErr != nil {
		return errors.Join(runErr, stopErr)
	}
	return runErr
}

func shutdownHTTP(server *http.Server) error {
	// A connection waiting for its first header can remain active until
	// ReadHeaderTimeout. Leave time for net/http to observe it closing.
	budget := max(5*time.Second, server.ReadHeaderTimeout+2*time.Second)
	ctx, cancel := context.WithTimeout(context.Background(), budget)
	defer cancel()
	if err := server.Shutdown(ctx); err != nil {
		return fmt.Errorf("drain HTTP connections: %w", err)
	}
	return nil
}

func mountLoreAuth(mux *http.ServeMux, service *loreauth.Service) {
	mux.Handle("GET "+loreauth.JWKSPath, service)
	mux.Handle("GET "+loreauth.DiscoveryPath, service)
	mux.Handle("POST "+loreauth.DeviceAuthorizationPath, http.HandlerFunc(service.ServeDeviceAuthorization))
	mux.Handle("POST "+loreauth.DeviceTokenPath, http.HandlerFunc(service.ServeDeviceToken))
	mux.Handle("POST "+loreauth.DeviceRevocationPath, http.HandlerFunc(service.ServeDeviceRevocation))
	mux.Handle("/epic_urc.UrcAuthApi/", service)
	mux.Handle("/ucs.auth.RebacApi/", service)
}

func loadSigningKey(cfg config) ([]byte, error) {
	if cfg.loreSigningKeyPEM != "" {
		return []byte(cfg.loreSigningKeyPEM), nil
	}
	// Without a fixed key every restart invalidates tokens already stored by
	// native Lore clients, which then prefer their stale identity and fail with
	// an unexplained authorization error. Generate once and keep it.
	if cfg.loreSigningKeyFile == "" {
		return nil, nil
	}
	data, err := os.ReadFile(cfg.loreSigningKeyFile)
	if err == nil {
		return data, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("read Lore signing key: %w", err)
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, fmt.Errorf("generate Lore signing key: %w", err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, fmt.Errorf("encode Lore signing key: %w", err)
	}
	if dir := filepath.Dir(cfg.loreSigningKeyFile); dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("create Lore signing key directory: %w", err)
		}
	}
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	if err := os.WriteFile(cfg.loreSigningKeyFile, pemBytes, 0o600); err != nil {
		return nil, fmt.Errorf("write Lore signing key: %w", err)
	}
	return pemBytes, nil
}

func dialableBaseURL(address net.Addr) string {
	host, port, err := net.SplitHostPort(address.String())
	if err != nil {
		return "http://" + address.String()
	}
	ip := net.ParseIP(host)
	if host == "" || host == "0.0.0.0" || (ip != nil && ip.IsUnspecified()) {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port)
}

func cmdMigrate(ctx context.Context, cfg config) error {
	db, err := openMigratedDatabase(ctx, cfg)
	if err != nil {
		return err
	}
	return db.Close()
}

func openMigratedDatabase(ctx context.Context, cfg config) (*sql.DB, error) {
	connectCtx, cancelConnect := context.WithTimeout(ctx, 30*time.Second)
	db, err := store.Open(connectCtx, cfg.databaseURL)
	cancelConnect()
	if err != nil {
		return nil, store.RedactDatabaseError(cfg.databaseURL, err)
	}

	timeout := cfg.databaseMigrationTimeout
	if timeout <= 0 {
		timeout = instanceconfig.DefaultDatabaseMigrationTimeoutSeconds * time.Second
	}
	migrationCtx, cancelMigration := context.WithTimeout(ctx, timeout)
	defer cancelMigration()
	if err := store.Migrate(migrationCtx, db); err != nil {
		_ = db.Close()
		if ctx.Err() == nil && errors.Is(migrationCtx.Err(), context.DeadlineExceeded) {
			return nil, fmt.Errorf("database schema migration exceeded %s; check database health or increase database.migration_timeout_seconds: %w", timeout, store.RedactDatabaseError(cfg.databaseURL, err))
		}
		return nil, store.RedactDatabaseError(cfg.databaseURL, err)
	}
	// Promote the earliest existing account exactly once on deployments that
	// predate instance administration. Fresh installs with no users are a
	// no-op; the first registration claims the bootstrap marker instead.
	if _, err := instance.EnsureBootstrapAdmin(migrationCtx, db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("bootstrap instance administrator: %w", store.RedactDatabaseError(cfg.databaseURL, err))
	}
	return db, nil
}

func cmdHealthcheck(ctx context.Context, cfg config, stdout, stderr io.Writer, ready ...bool) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	path := "/health"
	if len(ready) > 0 && ready[0] {
		path = "/ready"
	}
	host, port, err := net.SplitHostPort(cfg.bindAddress)
	if err != nil {
		return err
	}
	switch host {
	case "", "0.0.0.0":
		host = "127.0.0.1"
	case "::":
		host = "::1"
	}
	url := "http://" + net.JoinHostPort(host, port) + path
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		fmt.Fprintf(stderr, "unhealthy: %v\n", err)
		return errUnhealthy
	}
	defer resp.Body.Close()

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		fmt.Fprintf(stderr, "unhealthy: status %d\n", resp.StatusCode)
		return errUnhealthy
	}
	fmt.Fprintln(stdout, "healthy")
	return nil
}

func application(cli lore.CLI, db *sql.DB, webDir, repoRoot string) http.Handler {
	return applicationWithState(cli, db, webDir, repoRoot, nil)
}

func applicationWithState(cli lore.CLI, db *sql.DB, webDir, repoRoot string, state *serviceState) http.Handler {
	root := repoRoot
	if root == "" {
		root = defaultRepoRoot
	}
	return applicationWithRepoOptions(cli, db, webDir, root, state, repoapi.Options{Root: root})
}

func applicationWithRepoOptions(
	cli lore.CLI,
	db *sql.DB,
	webDir, repoRoot string,
	state *serviceState,
	repoOptions repoapi.Options,
	managers ...*instanceconfig.Manager,
) http.Handler {
	var manager *instanceconfig.Manager
	if len(managers) != 0 {
		manager = managers[0]
	}
	mux := routesWithState(cli, db, webDir, state, manager)
	userID := func(r *http.Request) (string, error) { return authapi.UserID(r, db, manager) }
	mux.HandleFunc("GET /api/v1/diagnostics", diagnostics(db, cli))
	reauthenticateAdmin := authapi.Register(mux, db, manager)
	var sampleUsage func() instanceusage.Snapshot
	if state != nil && state.usage != nil {
		sampleUsage = state.usage.Snapshot
	}
	adminapi.Register(mux, db, userID, adminapi.Options{
		ReauthenticateAdmin:  reauthenticateAdmin,
		ResourceUsage:        sampleUsage,
		Version:              version,
		Configuration:        manager,
		BackupStatus:         backupStatus(manager),
		DatabaseBackupStatus: independentDatabaseBackupStatus(manager),
		LoreStatus: func(ctx context.Context) adminapi.LoreStatus {
			message, err := cli.Version(ctx)
			if err != nil {
				return adminapi.LoreStatus{
					Status:  "not_configured",
					Message: "Lore CLI unavailable",
				}
			}
			return adminapi.LoreStatus{
				Status:  "available",
				Version: message,
				Message: "Lore CLI available",
			}
		},
	})
	projectapi.Register(mux, db, userID, manager)
	if repoRoot == "" {
		repoRoot = defaultRepoRoot
	}
	if repoOptions.Root == "" {
		repoOptions.Root = repoRoot
	}
	repoOptions.Configuration = manager
	instanceCodeOwners := func() bool { return instanceconfig.RequireCodeOwnerApproval(manager) }
	if orm, err := store.OpenGORMFromDB(db); err == nil {
		workaccess.Register(mux, orm, userID)
		workdirectory.Register(mux, orm, userID)
		workfeed.Register(mux, orm, userID, repoapi.NativeActivityReader(orm, cli, repoOptions))
		workmail.RegisterPreferences(mux, orm, manager, userID, authapi.WriteError)
	}
	issues := http.NewServeMux()
	issueReads := issueapi.RegisterWithConfiguration(issues, db, userID, manager)
	markdownembed.Register(mux, manager)
	repositories := repoapi.RegisterWithOptions(mux, db, userID, cli, repoOptions)
	var preparedOwner workqueue.PreparedCodeOwnerMatcher
	if !manager.ReadOnlyMode() {
		preparedOwner = repositories.PreparedCodeOwnerUsernames
	}
	workqueue.RegisterManagedWithMergeActions(mux, db, userID, repoOptions.RemoteBaseURL != "" && repoOptions.Tokens != nil, instanceCodeOwners, repositories.VerifyMergedSourceArchive, preparedOwner, authapi.WriteError)
	workqueue.RegisterReviewThreads(mux, db, userID, repositories.VerifyReviewAnchor, authapi.WriteError)
	workqueue.RegisterReviewedFiles(mux, db, userID, repositories.VerifyReviewFile, authapi.WriteError)
	workqueue.RegisterCodeOwnerSuggestionsWithConfiguration(mux, db, userID, repositories.CodeOwnerUsernames, authapi.WriteError, instanceCodeOwners, repositories.PreparedCodeOwnerUsernames)
	apidocs.Register(mux)
	personalReads := registerPersonalAPITokens(mux, db, manager, userID, repositories, issueReads)
	teamReads := registerTeamReportingTokens(mux, db, manager, userID, issueReads)
	// The literal by-path route takes precedence over repository ID routes.
	app := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/v1/repos/by-path/") {
			if _, pattern := issues.Handler(r); pattern != "" {
				issues.ServeHTTP(w, r)
				return
			}
		}
		mux.ServeHTTP(w, r)
	})
	handler := teamReads(personalReads(authenticationGate(db, manager)(app)))
	if manager.ReadOnlyMode() {
		handler = readOnlyWebPolicy(handler)
	}
	return handler
}

// authenticationGate enforces the instance-wide require_authentication policy.
// The current live TOML policy takes effect on the next request.
//
// Anonymous browser navigation is redirected to the sign-in page; anonymous API
// requests receive the contract's 401 JSON envelope. Sign-in, registration,
// health, diagnostics-adjacent probes, Lore's public auth discovery/exchange,
// and the static assets needed to render the web shell stay reachable so a
// user can authenticate. Signed-in requests continue to their handlers, which
// keep enforcing CSRF, Origin, and repository visibility rules unchanged.
func authenticationGate(db *sql.DB, managers ...*instanceconfig.Manager) func(http.Handler) http.Handler {
	var manager *instanceconfig.Manager
	if len(managers) != 0 {
		manager = managers[0]
	}
	orm, err := store.OpenGORMFromDB(db)
	if err != nil {
		// Without a database handle the gate cannot read policy; leave routing
		// to the handlers rather than blocking the whole instance.
		return func(next http.Handler) http.Handler { return next }
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			policy := manager.WebPolicy()
			exempt := authenticationExemptPath(r.URL.Path)
			if policy.Required {
				exempt = webPolicyExemptPath(r.URL.Path)
			}
			if exempt || repoapi.RepositoryMetadataCapabilityRoute(r) || repoapi.LabelBotCapabilityRoute(r) {
				next.ServeHTTP(w, r)
				return
			}
			settings, err := instance.Policy(r.Context(), orm, manager)
			if err != nil {
				// Fail closed: a policy that cannot be read must not silently
				// expose anonymous browsing.
				if isAPIPath(r.URL.Path) {
					httpjson.WriteError(w, http.StatusServiceUnavailable, "instance settings unavailable")
					return
				}
				http.Error(w, "instance settings unavailable", http.StatusServiceUnavailable)
				return
			}
			if !settings.RequireAuthentication && !policy.Required {
				next.ServeHTTP(w, r)
				return
			}
			if user, ok := authapi.SessionUserID(r, db, manager); ok {
				if policy.Required && !checkWebPolicy(w, r, orm, user, policy.Revision) {
					return
				}
				next.ServeHTTP(w, r)
				return
			}
			if isAPIPath(r.URL.Path) {
				httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
				return
			}
			// Browser navigation: send the visitor to the static sign-in shell.
			target := "/sign-in"
			if r.Method == http.MethodGet || r.Method == http.MethodHead {
				http.Redirect(w, r, target, http.StatusFound)
				return
			}
			http.Redirect(w, r, target, http.StatusSeeOther)
		})
	}
}

// authenticationExemptPath lists endpoints that must remain reachable while
// require_authentication is enabled. Everything under /api/ that is not listed
// is gated; the file-extension allowance only applies to the static web shell.
func authenticationExemptPath(path string) bool {
	switch path {
	case "/health",
		"/ready",
		authapi.WebPolicyPath,
		"/terms",
		"/terms/",
		authapi.PasskeyStatusPath,
		authapi.PasskeyLoginStartPath,
		authapi.PasskeyLoginFinishPath,
		repoapi.RevisionStatusIngestPath,
		repoapi.CIWorkerPath,
		"/api/v1/instance",
		"/api/v1/instance/icon",
		adminapi.RegistrationWelcomePath,
		repoapi.PreviewPluginsPath,
		"/api/v1/auth/login",
		"/api/v1/auth/register",
		authapi.WebOIDCStatusPath,
		authapi.WebOIDCStartPath,
		authapi.WebOIDCCallbackPath,
		authapi.WebOIDCCompletePath,
		"/sign-in",
		"/sign-in/",
		"/register",
		"/register/",
		loreauth.JWKSPath,
		loreauth.DiscoveryPath,
		loreauth.DeviceAuthorizationPath,
		loreauth.DeviceTokenPath,
		loreauth.DeviceRevocationPath:
		return true
	}
	// Lore's native auth exchange (and the legacy alias) is mounted outside the
	// application router but is exempt here in case the gate is applied around
	// the whole server mux in future.
	if strings.HasPrefix(path, "/ucs.auth.RebacApi/") || strings.HasPrefix(path, "/epic_urc.UrcAuthApi/") {
		return true
	}
	if strings.HasPrefix(path, "/api/") {
		return false
	}
	// Static SvelteKit assets and other files with an extension are needed to
	// render the sign-in page. Files under a repository's raw API path never
	// reach this branch because /api/ is handled above.
	if strings.HasPrefix(path, "/_app/") {
		return true
	}
	name := path[strings.LastIndex(path, "/")+1:]
	_, profileRepo := teamprofile.RequiredVisibility(name)
	return !profileRepo && strings.Contains(name, ".")
}

func isAPIPath(path string) bool {
	return path == "/api" || strings.HasPrefix(path, "/api/")
}

func diagnostics(db *sql.DB, cli lore.CLI) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := db.PingContext(r.Context()); err != nil {
			// The baseline maps database health failures to an internal error.
			httpjson.WriteError(w, http.StatusInternalServerError, "database unavailable")
			return
		}

		message, err := cli.Version(r.Context())
		status := "available"
		if err != nil {
			status, message = "not_configured", "Lore CLI unavailable"
		} else {
			message = "Lore CLI available (" + message + ")"
		}

		httpjson.WriteJSON(w, http.StatusOK, map[string]any{
			"version": version,
			"database": map[string]any{
				"backend":         databaseBackend(db),
				"migration_state": migrationState(r.Context(), db),
				"pool_size":       db.Stats().MaxOpenConnections,
			},
			"lore_integration": map[string]string{"status": status, "message": message},
		})
	}
}

// databaseBackend names the configured SQL dialect for diagnostics.
func databaseBackend(db *sql.DB) string {
	dialect, ok := store.DialectOf(db)
	if !ok {
		return "unknown"
	}
	return string(dialect)
}

// migrationState reports how many application tables the current schema has.
func migrationState(ctx context.Context, db *sql.DB) string {
	present, total, err := store.SchemaStatus(ctx, db)
	if err != nil {
		return "unknown"
	}
	return fmt.Sprintf("%d/%d tables", present, total)
}
