package instanceconfig

import (
	"errors"
	"path/filepath"
	"strings"
)

const (
	DefaultPackageMaxFileBytes       int64 = 256 << 20
	DefaultPackageMaxRepositoryBytes int64 = 2 << 30
	DefaultPackageTimeoutSeconds     int64 = 600
)

var packageSettings = []Setting{
	{Key: "packages.storage_root", Label: "Package storage directory", Description: "Private local storage for new repository package payloads. Empty keeps database-only storage. Existing database payloads stay readable and are not migrated.", Constraints: "A dedicated canonical absolute directory, or empty.", Default: "", Restart: true, DeploymentReason: "Provision a persistent private volume on the host. Do not change or remove it while filesystem-backed packages exist.", Validate: validatePackageStorageRoot, Env: []string{"SOURCELAB_PACKAGE_STORAGE_ROOT"}},
	{Key: "packages.max_file_bytes", Label: "Maximum package upload bytes", Description: "Maximum bytes per new upload when the filesystem package backend is enabled. Database-only deployments retain the 8 MiB limit.", Constraints: "1–1073741824 bytes; no larger than the repository quota.", Default: DefaultPackageMaxFileBytes, Restart: true, DeploymentReason: "This bounds staging disk usage and should be set alongside the host's volume and proxy limits.", Validate: integerRange(1, 1<<30), Env: []string{"SOURCELAB_PACKAGE_MAX_FILE_BYTES"}},
	{Key: "packages.max_repository_bytes", Label: "Repository package quota bytes", Description: "Maximum total active package bytes in one repository when the filesystem backend is enabled, including legacy database payloads. Lowering this does not remove existing packages.", Constraints: "1–1099511627776 bytes.", Default: DefaultPackageMaxRepositoryBytes, Restart: true, DeploymentReason: "This bounds package capacity per repository; also set a host volume quota and monitor disk space.", Validate: integerRange(1, 1<<40), Env: []string{"SOURCELAB_PACKAGE_MAX_REPOSITORY_BYTES"}},
	{Key: "packages.transfer_timeout_seconds", Label: "Package transfer timeout", Description: "Time budget for upload and download in filesystem package mode. Database-only deployments retain their existing timeouts.", Constraints: "30–3600 seconds.", Default: DefaultPackageTimeoutSeconds, Restart: true, DeploymentReason: "This is read at startup. Match the connection limits of any reverse proxy.", Validate: integerRange(30, 3600), Env: []string{"SOURCELAB_PACKAGE_TRANSFER_TIMEOUT_SECONDS"}},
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
