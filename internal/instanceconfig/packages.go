package instanceconfig

import (
	"errors"
	"path/filepath"
	"strings"

	"github.com/Open-VCS/SourceLab/internal/packageblob"
)

const (
	DefaultPackageMaxFileBytes       int64 = 256 << 20
	DefaultPackageMaxRepositoryBytes int64 = 2 << 30
	DefaultPackageTimeoutSeconds     int64 = 600
)

var packageSettings = []Setting{
	{Key: "packages.storage_root", Label: "Package storage directory", Description: "Private local package volume for filesystem payloads and S3 transfer staging. Empty keeps database-only storage. Existing payloads are not migrated.", Constraints: "A dedicated canonical absolute directory, or empty.", Default: "", Restart: true, DeploymentReason: "Provision a persistent private volume on the host. Do not change or remove it while filesystem-backed packages exist.", Validate: validatePackageStorageRoot, Env: []string{"SOURCELAB_PACKAGE_STORAGE_ROOT"}},
	{Key: "packages.max_file_bytes", Label: "Maximum package upload bytes", Description: "Maximum bytes per new upload when filesystem or S3 package storage is enabled. Database-only deployments retain the 8 MiB limit.", Constraints: "1–1073741824 bytes; no larger than the repository quota.", Default: DefaultPackageMaxFileBytes, Restart: true, DeploymentReason: "This bounds staging disk usage and should be set alongside the host's volume and proxy limits.", Validate: integerRange(1, 1<<30), Env: []string{"SOURCELAB_PACKAGE_MAX_FILE_BYTES"}},
	{Key: "packages.max_repository_bytes", Label: "Repository package quota bytes", Description: "Maximum total active package bytes in one repository when filesystem or S3 package storage is enabled, including legacy database payloads. Lowering this does not remove existing packages.", Constraints: "1–1099511627776 bytes.", Default: DefaultPackageMaxRepositoryBytes, Restart: true, DeploymentReason: "This bounds package capacity per repository; also set a host volume quota and monitor disk space.", Validate: integerRange(1, 1<<40), Env: []string{"SOURCELAB_PACKAGE_MAX_REPOSITORY_BYTES"}},
	{Key: "packages.transfer_timeout_seconds", Label: "Package transfer timeout", Description: "Time budget for upload and download in filesystem or S3 package mode. Database-only deployments retain their existing timeouts.", Constraints: "30–3600 seconds.", Default: DefaultPackageTimeoutSeconds, Restart: true, DeploymentReason: "This is read at startup. Match the connection limits of any reverse proxy.", Validate: integerRange(30, 3600), Env: []string{"SOURCELAB_PACKAGE_TRANSFER_TIMEOUT_SECONDS"}},
	{Key: "packages.s3_bucket", Label: "S3 package bucket", Description: "Private, pre-provisioned S3-compatible bucket for new package payloads. Empty disables the S3 backend.", Constraints: "3–63 lowercase letters, digits and hyphens, or empty; no dots.", Default: "", Restart: true, DeploymentReason: "Before setting or changing this, provision the private bucket and back up the existing objects.", Env: []string{"SOURCELAB_PACKAGE_S3_BUCKET"}},
	{Key: "packages.s3_prefix", Label: "S3 package key prefix", Description: "Dedicated prefix reserved exclusively for this SourceLab database and shared staging volume.", Constraints: "Safe nonempty slash-separated path segments; no trailing slash.", Default: "", Restart: true, DeploymentReason: "Keep this prefix dedicated to one installation; cleanup reconciles against its database.", Env: []string{"SOURCELAB_PACKAGE_S3_PREFIX"}},
	{Key: "packages.s3_region", Label: "S3 package region", Description: "Signing region for the configured bucket.", Default: "us-east-1", Restart: true, DeploymentReason: "Match the operator-provisioned bucket's region.", Env: []string{"SOURCELAB_PACKAGE_S3_REGION"}},
	{Key: "packages.s3_endpoint", Label: "S3 package endpoint", Description: "Optional custom S3-compatible HTTPS origin. Empty uses the AWS endpoint for the selected region.", Constraints: "HTTPS origin without userinfo, path, query, or fragment.", Default: "", Restart: true, DeploymentReason: "The endpoint must be an operator-trusted service with a trusted TLS certificate.", Env: []string{"SOURCELAB_PACKAGE_S3_ENDPOINT"}},
	{Key: "packages.s3_path_style", Label: "Use path-style S3 addressing", Description: "Use origin/bucket/object rather than bucket.origin/object. Enable if the provider requires it.", Default: false, Restart: true, DeploymentReason: "Match the operator-provisioned S3 endpoint's addressing mode.", Env: []string{"SOURCELAB_PACKAGE_S3_PATH_STYLE"}},
	{Key: "packages.s3_access_key", Label: "S3 package access key ID", Description: "Prefix-scoped credential identifier. Prefer a mounted secret file.", Default: "", Restart: true, Sensitive: true, SecretFileKey: "packages.s3_access_key_file", Env: []string{"SOURCELAB_PACKAGE_S3_ACCESS_KEY"}},
	{Key: "packages.s3_access_key_file", Label: "S3 package access key file", Description: "Mounted file containing the S3 access key ID.", Default: "", Restart: true, Sensitive: true},
	{Key: "packages.s3_secret_key", Label: "S3 package secret key", Description: "Prefix-scoped signing secret. Prefer a mounted secret file.", Default: "", Restart: true, Sensitive: true, SecretFileKey: "packages.s3_secret_key_file", Env: []string{"SOURCELAB_PACKAGE_S3_SECRET_KEY"}},
	{Key: "packages.s3_secret_key_file", Label: "S3 package secret key file", Description: "Mounted file containing the S3 signing secret.", Default: "", Restart: true, Sensitive: true},
	{Key: "packages.s3_session_token", Label: "S3 package session token", Description: "Optional session token for temporary credentials. Configure credential rotation before expiry.", Default: "", Restart: true, Sensitive: true, SecretFileKey: "packages.s3_session_token_file", Env: []string{"SOURCELAB_PACKAGE_S3_SESSION_TOKEN"}},
	{Key: "packages.s3_session_token_file", Label: "S3 package session token file", Description: "Mounted file containing an optional S3 session token.", Default: "", Restart: true, Sensitive: true},
}

func validatePackageStorageRoot(v any) error {
	raw := v.(string)
	if raw == "" {
		return nil
	}
	if strings.TrimSpace(raw) != raw || strings.Contains(raw, "\\") {
		return errors.New("must be a canonical absolute directory or empty")
	}
	return validateBackupRoot(v)
}

func validatePackageSettings(values map[string]any) error {
	file, _ := values["packages.max_file_bytes"].(int64)
	repository, _ := values["packages.max_repository_bytes"].(int64)
	if file > 0 && repository > 0 && file > repository {
		return errors.New("packages.max_file_bytes must not exceed packages.max_repository_bytes")
	}
	root, _ := values["packages.storage_root"].(string)
	object := PackageS3Config(values)
	if object.Enabled() {
		if root == "" {
			return errors.New("S3 package storage requires packages.storage_root for bounded private staging")
		}
		if err := object.Validate(); err != nil {
			return err
		}
		storageMode, _ := values["backups.mode"].(string)
		enabled, _ := values["backups.enabled"].(bool)
		if enabled && storageMode == "incremental" {
			return errors.New("S3 package storage requires full tar archives, not incremental instance backups")
		}
	}
	if root == "" {
		return nil
	}
	for _, key := range []string{"repositories.root", "lore.data_root", "server.web_directory", "backups.storage_root", "database_backups.storage_root"} {
		other, _ := values[key].(string)
		if other != "" && filepath.IsAbs(other) && packagePathsOverlap(root, other) {
			return errors.New("packages.storage_root must not overlap " + key)
		}
	}
	return nil
}

func packagePathsOverlap(a, b string) bool {
	within := func(base, target string) bool {
		rel, err := filepath.Rel(base, target)
		return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
	}
	return within(a, b) || within(b, a)
}

// PackageS3Config reads the resolved startup configuration, including mounted
// secrets. Do not serialize or log the returned values.
func PackageS3Config(values map[string]any) packageblob.S3Config {
	return readS3Config(values, "packages.")
}

func readS3Config(values map[string]any, section string) packageblob.S3Config {
	str := func(key string) string { value, _ := values[section+key].(string); return value }
	pathStyle, _ := values[section+"s3_path_style"].(bool)
	return packageblob.S3Config{
		Bucket: str("s3_bucket"), Prefix: str("s3_prefix"), Region: str("s3_region"), Endpoint: str("s3_endpoint"),
		AccessKey: str("s3_access_key"), SecretKey: str("s3_secret_key"), SessionToken: str("s3_session_token"), PathStyle: pathStyle,
	}
}
