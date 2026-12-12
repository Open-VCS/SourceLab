// Package brandmigration contains the pre-rebrand identifiers needed to read
// existing installations and interoperate with clients during an upgrade.
package brandmigration

import (
	"os"
	"strings"
)

const (
	LegacyResticStageMarker     = ".sourcelab-restic-stage"
	EnvPrefix                   = "SOURCELAB_"
	ConfigPath                  = "/data/sourcelab.toml"
	DatabaseFilename            = "sourcelab.db"
	SessionCookie               = "sourcelab_session"
	CSRFCookie                  = "sourcelab_csrf"
	LoreSigningKeyID            = "sourcelab"
	CILeaseHeader               = "X-SourceLab-CI-Lease"
	MergeChecklistHeader        = "X-SourceLab-Merge-Checklist"
	MirrorEncryptionContext     = "sourcelab/repository-mirror-secret/v1\x00"
	CIVariableEncryptionContext = "sourcelab/repository-ci-variable/v1\x00"
	TOTPEncryptionContext       = "sourcelab:browser-totp:v1:"
	TOTPRecoveryContext         = "sourcelab:browser-totp-recovery:v1:"
	MirrorTreeContext           = "sourcelab-mirror-tree-v1\x00"
	MirrorReviewContext         = "sourcelab:mirror:"
	PullIDContext               = "sourcelab-web-pull:"
	PluginSigningContext        = "SourceLab preview-plugin v1\x00"
	DeviceSessionContext        = "sourcelab:ucs-auth:"
	OIDCDigestContext           = "SourceLab web OIDC/"
	WebhookHeaderPrefix         = "X-SourceLab-"
	LegacyWebDirectory          = "/opt/sourcelab/web"
	PackageChecksumMetadata     = "sourcelab-sha256"
)

func LegacyEnv(name string) (string, bool) {
	suffix, ok := strings.CutPrefix(name, "VERSIONLAB_")
	if !ok || strings.HasPrefix(suffix, "TEST_") {
		return "", false
	}
	return EnvPrefix + suffix, true
}

func LookupEnv(name string) (string, bool) {
	value, set := os.LookupEnv(name)
	if set && value != "" {
		return value, true
	}
	if legacy, ok := LegacyEnv(name); ok {
		if previous, exists := os.LookupEnv(legacy); exists {
			return previous, true
		}
	}
	return value, set
}

func Getenv(name string) string {
	value, _ := LookupEnv(name)
	return value
}

// PreferExistingLegacyPath uses the old path only when the new one does not
// exist. An inaccessible file is not treated as missing.
func PreferExistingLegacyPath(current, legacy string) string {
	if _, err := os.Lstat(current); os.IsNotExist(err) {
		if _, oldErr := os.Lstat(legacy); !os.IsNotExist(oldErr) {
			return legacy
		}
	}
	return current
}
