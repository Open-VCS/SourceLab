// Command sourcelab runs the Go backend under development.
//
// It exposes the same top-level commands as the Rust baseline:
//
//	sourcelab serve        Start the HTTP server (default)
//	sourcelab migrate      Apply database migrations
//	sourcelab healthcheck  Probe a running server's /health endpoint
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/authapi"
	"github.com/Open-VCS/SourceLab/internal/issueapi"
	"github.com/Open-VCS/SourceLab/internal/lore"
	"github.com/Open-VCS/SourceLab/internal/projectapi"
	"github.com/Open-VCS/SourceLab/internal/repoapi"
	"github.com/Open-VCS/SourceLab/internal/store"
)

const (
	version = "0.1.0"

	defaultDatabaseURL = "sqlite://./.data/sourcelab.db?mode=rwc"
	defaultBindAddress = "127.0.0.1:8080"
	defaultRepoRoot    = ".data/go-lore/repos"
)

var (
	errUsage     = errors.New("usage")
	errUnhealthy = errors.New("unhealthy")
)

// config mirrors the Rust baseline's ServerConfig/DatabaseConfig inputs while
// accepting both the Go-rewrite environment names and the original names.
type config struct {
	bindAddress string
	databaseURL string
	webDir      string
	repoRoot    string
	loreBinary  string
}

// loadConfig reads the first non-empty alias for each setting. Go-specific
// names take precedence so existing Go deployments keep working; the Rust
// baseline names remain accepted for cutover parity.
func loadConfig() config {
	return config{
		bindAddress: firstEnv(defaultBindAddress, "SOURCELAB_GO_ADDR", "SOURCELAB_API_BIND"),
		databaseURL: firstEnv(defaultDatabaseURL, "SOURCELAB_DATABASE_URL"),
		webDir:      firstEnv("", "SOURCELAB_WEB_DIR", "SOURCELAB_STATIC_ASSETS_PATH"),
		repoRoot: firstEnv(defaultRepoRoot,
			"SOURCELAB_LORE_REPO_ROOT",
			"SOURCELAB_REPOSITORY_ROOT",
			"SOURCELAB_LORE_DATA_ROOT",
		),
		loreBinary: firstEnv("", "SOURCELAB_LORE_BIN", "SOURCELAB_LORE_CLI_BINARY"),
	}
}

func firstEnv(fallback string, names ...string) string {
	for _, name := range names {
		if value := os.Getenv(name); value != "" {
			return value
		}
	}
	return fallback
}

func routes(_ lore.CLI, db *sql.DB, webDir string) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "healthy", "version": version})
	})
	if webDir != "" {
		web := os.DirFS(webDir)
		files := http.FileServerFS(web)
		mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
			name := strings.TrimPrefix(r.URL.Path, "/")
			if name == "api" || strings.HasPrefix(name, "api/") {
				http.NotFound(w, r)
				return
			}
			if f, err := web.Open(name); err == nil {
				_ = f.Close()
				files.ServeHTTP(w, r)
				return
			}
			if strings.HasPrefix(name, "_app/") || strings.Contains(r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:], ".") {
				http.NotFound(w, r)
				return
			}
			http.ServeFileFS(w, r, web, "index.html")
		})
	}
	mux.HandleFunc("GET /ready", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		// Match the baseline readiness contract: one database component with
		// the backend named in its message.
		component := map[string]string{
			"name":    "database",
			"status":  "ready",
			"message": "backend=sqlite",
		}
		status, code := "healthy", http.StatusOK
		if db == nil || db.PingContext(ctx) != nil {
			component["status"] = "not_ready"
			status, code = "unhealthy", http.StatusServiceUnavailable
		}
		writeJSON(w, code, map[string]any{
			"status":     status,
			"version":    version,
			"components": []map[string]string{component},
		})
	})
	return mux
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdout, os.Stderr); err != nil {
		switch {
		case errors.Is(err, errUsage):
			fmt.Fprintln(os.Stderr, "Usage: sourcelab <serve|migrate|healthcheck>")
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

	cfg := loadConfig()
	switch command {
	case "serve":
		return cmdServe(ctx, cfg)
	case "migrate":
		return cmdMigrate(ctx, cfg)
	case "healthcheck":
		return cmdHealthcheck(ctx, cfg, stdout, stderr)
	default:
		return fmt.Errorf("%w: unknown command %q", errUsage, command)
	}
}

func cmdServe(ctx context.Context, cfg config) error {
	cli, err := lore.Open(cfg.loreBinary)
	if err != nil {
		return err
	}
	db, err := openMigratedDatabase(ctx, cfg.databaseURL)
	if err != nil {
		return err
	}
	defer db.Close()

	mux := application(cli, db, cfg.webDir, cfg.repoRoot)
	server := http.Server{
		Addr:              cfg.bindAddress,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      35 * time.Second,
	}
	log.Printf("starting sourcelab server on %s", cfg.bindAddress)
	return server.ListenAndServe()
}

func cmdMigrate(ctx context.Context, cfg config) error {
	db, err := openMigratedDatabase(ctx, cfg.databaseURL)
	if err != nil {
		return err
	}
	return db.Close()
}

func openMigratedDatabase(ctx context.Context, databaseURL string) (*sql.DB, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	db, err := store.Open(ctx, databaseURL)
	if err != nil {
		return nil, err
	}
	if err := store.Migrate(ctx, db); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

func cmdHealthcheck(ctx context.Context, cfg config, stdout, stderr io.Writer) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	url := "http://" + cfg.bindAddress + "/health"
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
	mux := routes(cli, db, webDir)
	mux.HandleFunc("GET /api/v1/diagnostics", diagnostics(db, cli))
	userID := func(r *http.Request) (string, error) { return authapi.UserID(r, db) }
	authapi.Register(mux, db)
	projectapi.Register(mux, db, userID)
	issues := http.NewServeMux()
	issueapi.Register(issues, db, userID)
	if repoRoot == "" {
		repoRoot = defaultRepoRoot
	}
	repoapi.Register(mux, db, userID, cli, repoRoot)
	// The literal by-path route takes precedence over repository ID routes.
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/v1/repos/by-path/") {
			if _, pattern := issues.Handler(r); pattern != "" {
				issues.ServeHTTP(w, r)
				return
			}
		}
		mux.ServeHTTP(w, r)
	})
}

func diagnostics(db *sql.DB, cli lore.CLI) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := db.PingContext(r.Context()); err != nil {
			// The baseline maps database health failures to an internal error.
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "database unavailable"})
			return
		}

		message, err := cli.Version(r.Context())
		status := "available"
		if err != nil {
			status, message = "not_configured", "Lore CLI unavailable"
		} else {
			message = "Lore CLI available (" + message + ")"
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"version": version,
			"database": map[string]any{
				"backend":         "sqlite",
				"migration_state": migrationState(r.Context(), db),
				"pool_size":       db.Stats().MaxOpenConnections,
			},
			"lore_integration": map[string]string{"status": status, "message": message},
		})
	}
}

// migrationState reports the same "<n> applied" value as the baseline's
// seaql_migrations diagnostics. A missing or unreadable ledger reports zero.
func migrationState(ctx context.Context, db *sql.DB) string {
	var applied int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM "seaql_migrations"`).Scan(&applied); err != nil {
		return "0 applied"
	}
	return fmt.Sprintf("%d applied", applied)
}
