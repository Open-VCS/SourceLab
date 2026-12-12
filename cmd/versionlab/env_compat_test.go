package main

import (
	"path/filepath"
	"strings"
)

// loadConfig reads the first non-empty alias for each setting. Go-specific
// names take precedence so existing Go deployments keep working; the Rust
// baseline names remain accepted for cutover parity.
func loadConfig() config {
	return config{
		bindAddress: firstEnv(defaultBindAddress, "VERSIONLAB_GO_ADDR", "VERSIONLAB_API_BIND"),
		databaseURL: firstEnv(defaultDatabaseURL, "VERSIONLAB_DATABASE_URL"),
		webDir:      firstEnv("", "VERSIONLAB_WEB_DIR", "VERSIONLAB_STATIC_ASSETS_PATH"),
		repoRoot: firstEnv(defaultRepoRoot,
			"VERSIONLAB_LORE_REPO_ROOT",
			"VERSIONLAB_REPOSITORY_ROOT",
			"VERSIONLAB_LORE_DATA_ROOT",
		),
		loreBinary:       firstEnv("", "VERSIONLAB_LORE_BIN", "VERSIONLAB_LORE_CLI_BINARY"),
		publicURL:        firstEnv("", "VERSIONLAB_PUBLIC_URL"),
		loreServerBinary: firstEnv("", "VERSIONLAB_LORE_SERVER_BINARY", "VERSIONLAB_LORE_SERVER_BIN"),
		loreDataRoot:     firstEnv("", "VERSIONLAB_LORE_DATA_ROOT"),
		lorePublicURL:    firstEnv("", "VERSIONLAB_LORE_PUBLIC_URL"),
		loreOIDCClientID: firstEnv("versionlab", "VERSIONLAB_LORE_AUTH_OIDC_CLIENT_ID"),
		loreSigningKeyFile: firstEnv(
			filepath.Join(firstEnv(".data", "VERSIONLAB_DATA_DIR"), "lore-signing-key.pem"),
			"VERSIONLAB_LORE_SIGNING_KEY_FILE",
		),
		loreSigningKeyPEM: firstEnv("", "VERSIONLAB_LORE_SIGNING_KEY"),
		loreJWTSecret:     firstEnv("", "VERSIONLAB_LORE_JWT_SECRET"),
		loreAudience:      splitEnvList("lore", "VERSIONLAB_LORE_AUTH_AUDIENCE", "VERSIONLAB_LORE_JWT_AUDIENCE"),
	}
}

func splitEnvList(fallback string, names ...string) []string {
	raw := firstEnv("", names...)
	if raw == "" {
		if fallback == "" {
			return nil
		}
		return []string{fallback}
	}
	var values []string
	for _, value := range strings.Split(raw, ",") {
		if value = strings.TrimSpace(value); value != "" {
			values = append(values, value)
		}
	}
	if len(values) == 0 && fallback != "" {
		return []string{fallback}
	}
	return values
}
