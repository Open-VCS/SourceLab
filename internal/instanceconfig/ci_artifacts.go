package instanceconfig

import (
	"errors"
	"strings"

	"github.com/Open-VCS/SourceLab/internal/packageblob"
)

// Start from the shared S3 configuration schema so endpoint, addressing,
// restart, environment, and mounted-secret semantics remain consistent.
func ciArtifactSettings() []Setting {
	var settings []Setting
	for _, source := range packageSettings {
		if !strings.HasPrefix(source.Key, "packages.s3_") {
			continue
		}
		source.Key = strings.Replace(source.Key, "packages.", "ci_artifacts.", 1)
		source.SecretFileKey = strings.Replace(source.SecretFileKey, "packages.", "ci_artifacts.", 1)
		source.Env = append([]string(nil), source.Env...)
		for i, value := range source.Env {
			source.Env[i] = strings.Replace(value, "SOURCELAB_PACKAGE_", "SOURCELAB_CI_ARTIFACT_", 1)
		}
		source.Label = strings.ReplaceAll(source.Label, "package", "CI artifact")
		source.Description = strings.ReplaceAll(source.Description, "package payloads", "named CI job artifacts")
		switch source.Key {
		case "ci_artifacts.s3_bucket":
			source.DeploymentReason = "Reserve a private bucket or non-overlapping prefix. Existing inline artifacts remain in the database."
		case "ci_artifacts.s3_prefix":
			source.Description = "Private object prefix reserved exclusively for short-lived SourceLab CI artifacts in this database."
			source.DeploymentReason = "Use a distinct prefix from package storage and other instances. Do not change it while cleanup receipts remain."
		}
		settings = append(settings, source)
	}
	return settings
}

func CIArtifactS3Config(values map[string]any) packageblob.S3Config {
	return readS3Config(values, "ci_artifacts.")
}

func validateCIArtifactSettings(values map[string]any) error {
	cfg := CIArtifactS3Config(values)
	if !cfg.Enabled() {
		return nil
	}
	if err := cfg.Validate(); err != nil {
		return errors.New(strings.ReplaceAll(err.Error(), "package", "CI artifact"))
	}
	packages := PackageS3Config(values)
	if packages.Enabled() && strings.EqualFold(strings.TrimSuffix(packages.Endpoint, "/"), strings.TrimSuffix(cfg.Endpoint, "/")) &&
		packages.Bucket == cfg.Bucket &&
		(strings.HasPrefix(cfg.Prefix+"/", packages.Prefix+"/") || strings.HasPrefix(packages.Prefix+"/", cfg.Prefix+"/")) {
		return errors.New("CI artifacts and packages require non-overlapping S3 prefixes")
	}
	return nil
}
