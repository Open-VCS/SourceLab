// Package repositorywiki owns the identity binding between a SourceLab
// repository and its hidden, ordinary native Lore companion.
package repositorywiki

import "strings"

const (
	Suffix         = ".wiki"
	StateActive    = "active"
	StatePreparing = "preparing"
	StateDisabled  = "disabled"
)

// Binding is keyed by the parent SourceLab UUID rather than a user-facing
// name. A companion is not a row in repositories, and has no separate
// visibility, project, or owner to drift from its parent.
type Binding struct {
	RepositoryID string `gorm:"size:36;primaryKey"`
	LoreID       string `gorm:"not null;size:32;uniqueIndex"`
	RemoteName   string `gorm:"not null;size:255;uniqueIndex"`
	StorageID    string `gorm:"not null;size:36;uniqueIndex"`
	State        string `gorm:"not null;size:20"`
	CreatedAt    int64  `gorm:"not null"`
}

func (Binding) TableName() string { return "repository_wikis" }

func IsCompanionName(name string) bool {
	return strings.HasSuffix(strings.ToLower(name), Suffix)
}

// RemoteName composes the companion's native name from the parent's
// immutable Lore name, not from its current SourceLab display path.
func RemoteName(parent string) (string, bool) {
	namespace, leaf, ok := strings.Cut(parent, "/")
	if !ok || namespace == "" || leaf == "" || len(parent)+len(Suffix) > 255 ||
		strings.ContainsAny(parent, "\\?# \t\r\n") || strings.Contains(leaf, "/") ||
		namespace == "." || namespace == ".." || leaf == "." || leaf == ".." || IsCompanionName(leaf) {
		return "", false
	}
	return parent + Suffix, true
}
