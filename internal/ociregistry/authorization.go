// Package ociregistry implements SourceLab's authority for OCI registry access.
// Distribution remains responsible for storing and serving OCI objects.
package ociregistry

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"

	"github.com/Open-VCS/SourceLab/internal/repositoryacl"
	"github.com/distribution/reference"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	pull = "pull"
	push = "push"
)

// Principal is the identity and ceiling supplied by a trusted credential
// verifier. An empty user is anonymous. An empty repository permits evaluation
// across all of the user's repositories, not access without a live grant.
type Principal struct {
	UserID       string
	RepositoryID string
	MayPush      bool
}

type access struct {
	Type    string   `json:"type"`
	Name    string   `json:"name"`
	Actions []string `json:"actions"`
}

// RepositoryID returns the exact database identity in a tagless registry
// name. Human-facing names do not participate in authorization or storage
// identity, so reusing a Team or repository slug never reuses its blobs.
func RepositoryID(name string) (string, bool) {
	namespace, rest, ok := strings.Cut(name, "/")
	if !ok || namespace != "r" {
		return "", false
	}
	id, image, ok := strings.Cut(rest, "/")
	if !ok || image == "" {
		return "", false
	}
	parsed, err := uuid.Parse(id)
	if err != nil || parsed == uuid.Nil || parsed.String() != id {
		return "", false
	}
	// WithName rejects tags, digests, invalid components and names that
	// exceed Distribution's name length. Keep the exact wire name.
	_, err = reference.WithName(name)
	return id, err == nil
}

const visibleRepository = "r.provisioning_state = 'active' AND r.lore_repository_id IS NOT NULL AND r.lore_repository_id <> ''"

var readRepositoryGrant = repositoryacl.Canonical.SQL(repositoryacl.ViewRepository, "r", "actor.id")
var writeRepositoryGrant = repositoryacl.Canonical.SQL(repositoryacl.PushRepository, "r", "actor.id")

type capabilities struct {
	pull bool
	push bool
}

// allowedRepository snapshots the current repository and account grants in
// one statement, including suspension and archive checks. A suspended or
// deleted authenticated account is not treated as an anonymous reader.
func allowedRepository(ctx context.Context, db *gorm.DB, p Principal, id string) (capabilities, error) {
	if p.RepositoryID != "" && p.RepositoryID != id {
		return capabilities{}, nil
	}
	row := db.WithContext(ctx).Raw(`
		SELECT CASE WHEN (r.visibility = 'public' OR `+readRepositoryGrant+`) THEN 1 ELSE 0 END,
		       CASE WHEN (r.archived = FALSE AND `+writeRepositoryGrant+`) THEN 1 ELSE 0 END
		FROM repositories r
		LEFT JOIN users actor ON actor.id = ? AND actor.suspended = FALSE
		WHERE r.id = ? AND `+visibleRepository+` AND (? = '' OR actor.id IS NOT NULL)`,
		p.UserID, id, p.UserID).Row()
	var read, write int
	switch err := row.Scan(&read, &write); {
	case errors.Is(err, sql.ErrNoRows):
		return capabilities{}, nil
	case err != nil:
		return capabilities{}, err
	default:
		return capabilities{pull: read == 1, push: p.UserID != "" && p.MayPush && write == 1}, nil
	}
}

func resolveAccess(ctx context.Context, db *gorm.DB, principal Principal, requested []string) ([]access, error) {
	grants := make([]access, 0, len(requested))
	cache := make(map[string]capabilities)
	positions := make(map[string]int)
	for _, raw := range requested {
		typ, tail, ok := strings.Cut(raw, ":")
		name, actions, valid := strings.Cut(tail, ":")
		if !ok || !valid || typ != "repository" {
			continue // Catalog and extension scopes are never granted.
		}
		id, valid := RepositoryID(name)
		if !valid {
			continue
		}
		perms, known := cache[id]
		if !known {
			var err error
			perms, err = allowedRepository(ctx, db, principal, id)
			if err != nil {
				return nil, err
			}
			cache[id] = perms
		}
		for _, action := range strings.Split(actions, ",") {
			if !(action == pull && perms.pull || action == push && perms.push) {
				continue
			}
			i, exists := positions[name]
			if !exists {
				i = len(grants)
				positions[name] = i
				grants = append(grants, access{Type: "repository", Name: name})
			}
			group := &grants[i]
			if !slices.Contains(group.Actions, action) {
				group.Actions = append(group.Actions, action)
			}
		}
	}
	return grants, nil
}
