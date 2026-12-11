package accountnamespace

import "strings"

// DefaultNamespaceSlugPrefix identifies the automatic namespace for personal
// repositories, whose suffix is the owning account UUID without hyphens.
const DefaultNamespaceSlugPrefix = "default-"

func DefaultNamespaceSlug(userID string) string {
	return DefaultNamespaceSlugPrefix + strings.ReplaceAll(userID, "-", "")
}
