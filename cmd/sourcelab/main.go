// Command sourcelab runs the Go backend under development.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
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

func routes(cli lore.CLI, db *sql.DB, webDir string) *http.ServeMux {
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
		components := []map[string]string{{"name": "database", "status": "ready"}, {"name": "lore", "status": "ready"}}
		status, code := "healthy", http.StatusOK
		if db == nil || db.PingContext(ctx) != nil {
			components[0]["status"] = "not_ready"
			status, code = "unhealthy", http.StatusServiceUnavailable
		}
		if loreVersion, err := cli.Version(ctx); err == nil {
			components[1]["message"] = loreVersion
		} else {
			components[1]["status"] = "not_ready"
			status, code = "unhealthy", http.StatusServiceUnavailable
		}
		writeJSON(w, code, map[string]any{"status": status, "version": version, "components": components})
	})
	return mux
}

const version = "0.1.0"

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func main() {
	cli, err := lore.Open(os.Getenv("SOURCELAB_LORE_BIN"))
	if err != nil {
		log.Fatal(err)
	}
	addr := os.Getenv("SOURCELAB_GO_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	db, err := store.Open(ctx, os.Getenv("SOURCELAB_DATABASE_URL"))
	if err == nil {
		err = store.Migrate(ctx, db)
	}
	cancel()
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	mux := application(cli, db, os.Getenv("SOURCELAB_WEB_DIR"), os.Getenv("SOURCELAB_LORE_REPO_ROOT"))
	server := http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 35 * time.Second}
	log.Fatal(server.ListenAndServe())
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
		repoRoot = ".data/go-lore/repos"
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
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "database unavailable"})
			return
		}
		message, err := cli.Version(r.Context())
		status := "available"
		if err != nil {
			status, message = "not_configured", "Lore CLI unavailable"
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"version":          version,
			"database":         map[string]any{"backend": "sqlite", "migration_state": "applied", "pool_size": db.Stats().OpenConnections},
			"lore_integration": map[string]string{"status": status, "message": message},
		})
	}
}
