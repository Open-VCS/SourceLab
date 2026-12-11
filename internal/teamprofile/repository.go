// Package teamprofile defines the reserved teamNamespace README repositories.
package teamprofile

import "strings"

const (
	PublicRepository  = ".sourcelab"
	PrivateRepository = ".sourcelab-private"
)

func RequiredVisibility(slug string) (string, bool) {
	switch slug {
	case PublicRepository:
		return "public", true
	case PrivateRepository:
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
