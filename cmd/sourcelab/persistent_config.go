package main

import (
	"path/filepath"
	"time"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/loreserver"
)

func loadPersistentConfig() (config, error) {
	path := instanceconfig.PathFromEnv()
	manager, err := instanceconfig.Open(path, instanceconfig.Options{ReadOnly: true, Validate: instanceconfig.ValidateRuntime})
	if err != nil {
		return config{}, err
	}
	return configFromManager(manager, path), nil
}

func configFromManager(manager *instanceconfig.Manager, path string) config {
	str := func(key string) string { return manager.Value(key).(string) }
	signingKeyPath := str("security.signing_key_file")
	if signingKeyPath == "" {
		signingKeyPath = filepath.Join(str("security.signing_key_directory"), "lore-signing-key.pem")
	}
	return config{
		databaseMigrationTimeout: time.Duration(manager.Value("database.migration_timeout_seconds").(int64)) * time.Second,

		configuration:      manager,
		configurationPath:  path,
		bindAddress:        str("server.bind_address"),
		databaseURL:        str("database.url"),
		webDir:             str("server.web_directory"),
		repoRoot:           str("repositories.root"),
		packageRoot:        str("packages.storage_root"),
		packageS3:          instanceconfig.PackageS3Config(manager.Values()),
		ciArtifactS3:       instanceconfig.CIArtifactS3Config(manager.Values()),
		packageMaxFile:     manager.Value("packages.max_file_bytes").(int64),
		packageMaxRepo:     manager.Value("packages.max_repository_bytes").(int64),
		packageTimeout:     time.Duration(manager.Value("packages.transfer_timeout_seconds").(int64)) * time.Second,
		loreBinary:         str("lore.cli_binary"),
		publicURL:          str("server.public_url"),
		loreServerBinary:   str("lore.server_binary"),
		loreDataRoot:       str("lore.data_root"),
		lorePublicURL:      str("lore.public_url"),
		loreOIDCClientID:   str("authentication.lore_oidc_client_id"),
		loreSigningKeyFile: signingKeyPath,
		loreSigningKeyPEM:  str("security.signing_key_pem"),
		loreJWTSecret:      str("security.legacy_jwt_secret"),
		loreAudience:       manager.Value("authentication.lore_audience").([]string),
	}
}

// managedLoreConfig translates only the settings SourceLab's supervisor
// actually consumes. Issuers, JWT verification and delegated authorization
// are wired by SourceLab, not replaced by unaffiliated child settings.
func managedLoreConfig(manager *instanceconfig.Manager) loreserver.Config {
	str := func(key string) string { return manager.Value(key).(string) }
	number := func(key string) int64 { return manager.Value(key).(int64) }
	publicURL := str("lore.public_url")
	tls := loreserver.TLSConfig{
		CertFile:  str("security.lore_tls_cert_file"),
		KeyFile:   str("security.lore_tls_key_file"),
		ChainFile: str("security.lore_tls_chain_file"),
		Dir:       str("security.lore_tls_directory"),
		Insecure:  manager.Value("security.lore_tls_insecure").(bool),
	}
	if mode := str("security.lore_tls_generate"); mode != "auto" {
		tls.SetGenerate(mode == "true")
	}
	return loreserver.Config{
		Binary:          str("lore.server_binary"),
		DataRoot:        str("lore.data_root"),
		AWSStore:        instanceconfig.LoreAWSStore(manager.Values()),
		Environment:     str("lore.environment"),
		BindHost:        str("lore.bind_host"),
		PublicPort:      uint16(number("lore.port")),
		HealthPort:      uint16(number("lore.health_port")),
		PublicURL:       publicURL,
		ExpectedVersion: str("lore.expected_version"),
		TLS:             tls,
		OTLP: loreserver.OTLPConfig{
			Endpoint:  str("logging.lore_otlp_endpoint"),
			QueueSize: int(number("logging.lore_otlp_queue_size")),
			Timeout:   time.Duration(number("logging.lore_otlp_timeout_millis")) * time.Millisecond,
		},
		StopGrace: time.Duration(number("lore.shutdown_grace_seconds")) * time.Second,
	}
}

// lookupRuntimeSetting preserves the env-only path for narrow standalone
// helpers and compatibility tests; a running SourceLab process always passes
// its validated settings manager.
func lookupRuntimeSetting(manager *instanceconfig.Manager, key, fallback string, env ...string) string {
	value := ""
	if manager == nil {
		value = firstEnv("", env...)
	} else {
		value = manager.Value(key).(string)
	}
	if value == "" {
		return fallback
	}
	return value
}
