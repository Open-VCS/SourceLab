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
		bindAddress: firstEnv(defaultBindAddress, "SOURCELAB_GO_ADDR", "SOURCELAB_API_BIND"),
		databaseURL: firstEnv(defaultDatabaseURL, "SOURCELAB_DATABASE_URL"),
		webDir:      firstEnv("", "SOURCELAB_WEB_DIR", "SOURCELAB_STATIC_ASSETS_PATH"),
		repoRoot: firstEnv(defaultRepoRoot,
			"SOURCELAB_LORE_REPO_ROOT",
			"SOURCELAB_REPOSITORY_ROOT",
			"SOURCELAB_LORE_DATA_ROOT",
		),
		loreBinary:       firstEnv("", "SOURCELAB_LORE_BIN", "SOURCELAB_LORE_CLI_BINARY"),
		publicURL:        firstEnv("", "SOURCELAB_PUBLIC_URL"),
		loreServerBinary: firstEnv("", "SOURCELAB_LORE_SERVER_BINARY", "SOURCELAB_LORE_SERVER_BIN"),
		loreDataRoot:     firstEnv("", "SOURCELAB_LORE_DATA_ROOT"),
		lorePublicURL:    firstEnv("", "SOURCELAB_LORE_PUBLIC_URL"),
		loreOIDCClientID: firstEnv("sourcelab", "SOURCELAB_LORE_AUTH_OIDC_CLIENT_ID"),
		loreSigningKeyFile: firstEnv(
			filepath.Join(firstEnv(".data", "SOURCELAB_DATA_DIR"), "lore-signing-key.pem"),
			"SOURCELAB_LORE_SIGNING_KEY_FILE",
		),
		loreSigningKeyPEM: firstEnv("", "SOURCELAB_LORE_SIGNING_KEY"),
		loreJWTSecret:     firstEnv("", "SOURCELAB_LORE_JWT_SECRET"),
		loreAudience:      splitEnvList("lore", "SOURCELAB_LORE_AUTH_AUDIENCE", "SOURCELAB_LORE_JWT_AUDIENCE"),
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
