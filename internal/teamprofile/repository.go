// Package teamprofile defines the reserved teamNamespace README repositories.
package teamprofile

import "strings"

const (
	PublicRepository        = ".versionlab"
	PrivateRepository       = ".versionlab-private"
	legacyPublicRepository  = ".sourcelab"
	legacyPrivateRepository = ".sourcelab-private"
)

func RequiredVisibility(slug string) (string, bool) {
	switch slug {
	case PublicRepository, legacyPublicRepository:
		return "public", true
	case PrivateRepository, legacyPrivateRepository:
		return "private", true
	default:
		return "", false
	}
}

// RemoteName is stable across teamNamespace and account renames. The native
// name is also reserved by the ordinary repository creation lease and index.
func RemoteName(orgID, slug string) string {
	return "profile-" + orgID + "/" + strings.TrimPrefix(slug, ".")
}

// ReservedSlugs keeps old profile repositories subject to the same visibility
// and ownership rules after upgrade.
func ReservedSlugs() []string {
	return []string{PublicRepository, PrivateRepository, legacyPublicRepository, legacyPrivateRepository}
}

func LegacySlug(slug string) string {
	switch slug {
	case PublicRepository:
		return legacyPublicRepository
	case PrivateRepository:
		return legacyPrivateRepository
	default:
		return slug
	}
}
