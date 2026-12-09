package loreauth

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
)

const runnerCheckoutPrefix = "repor_"

// RunnerCheckoutLifetime bounds the signed token independently of lease
// extensions. A worker that needs more time must obtain a new token using
// its currently valid lease.
const RunnerCheckoutLifetime = 90 * time.Second

// RunnerCheckoutGrant is the immutable repository and actor bound to one
// checkout attempt. Lease IDs must not be rebound or reused across attempts.
type RunnerCheckoutGrant struct {
	Lease        string
	ActorID      string
	RepositoryID string
	NativeID     string
	LeaseUntil   time.Time
}

// RunnerCheckoutLookup resolves a currently active checkout lease. The
// scheduler must recheck its assignment, eligibility, active worker, scope,
// actor and expiry on each call; unknown, retired or reallocated attempts
// return not found. A held lease is not itself a machine API credential:
// callers must authenticate the worker and confirm it owns the lease before
// calling IssueRunnerCheckoutToken.
type RunnerCheckoutLookup interface {
	FindRunnerCheckout(context.Context, string) (RunnerCheckoutGrant, bool, error)
}

func isRunnerCheckoutJTI(jti string) bool { return strings.HasPrefix(jti, runnerCheckoutPrefix) }
func canonicalCheckoutID(id string) bool {
	u, err := uuid.Parse(id)
	return err == nil && u != uuid.Nil && u.String() == id
}

func (s RepositoryTokenStore) findRunnerCheckout(ctx context.Context, jti string) (PersistedToken, bool, error) {
	lease := strings.TrimPrefix(jti, runnerCheckoutPrefix)
	if !canonicalCheckoutID(lease) || s.RunnerCheckout == nil || s.DB == nil {
		return PersistedToken{}, false, nil
	}
	grant, found, err := s.RunnerCheckout.FindRunnerCheckout(ctx, lease)
	if err != nil || !found {
		return PersistedToken{}, false, err
	}
	b, nativeErr := hex.DecodeString(grant.NativeID)
	if grant.Lease != lease || grant.ActorID == "" || !canonicalCheckoutID(grant.RepositoryID) ||
		nativeErr != nil || len(b) != 16 || hex.EncodeToString(b) != grant.NativeID || grant.LeaseUntil.IsZero() {
		return PersistedToken{}, false, nil
	}
	// Independent current actor/repository checks are deliberate, even if
	// the scheduler itself checked them when issuing the run.
	var actor string
	err = s.DB.QueryRowContext(ctx, "SELECT id FROM users WHERE id = ? AND suspended = FALSE", grant.ActorID).Scan(&actor)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && actor != grant.ActorID) {
		return PersistedToken{}, false, nil
	}
	if err != nil {
		return PersistedToken{}, false, err
	}
	resource := "urc-" + grant.NativeID
	allowed, err := (SQLRepositoryAccess{DB: s.DB}).ScopedTokenRead(ctx, actor, grant.RepositoryID, resource)
	if err != nil || !allowed {
		return PersistedToken{}, false, err
	}
	return PersistedToken{
		UserID: actor, JTI: jti, Scopes: ScopeRead, ExpiresAt: grant.LeaseUntil,
		ResourceID: resource, RepositoryID: grant.RepositoryID,
	}, true, nil
}

// IssueRunnerCheckoutToken returns the official Lore API-key JWT for an
// already-authorized checkout attempt. It is only usable against the
// selected repository; stock Lore does not bind read grants to a revision.
func (s *Service) IssueRunnerCheckoutToken(ctx context.Context, lease string) (string, error) {
	if !canonicalCheckoutID(lease) {
		return "", errTokenRejected
	}
	jti := runnerCheckoutPrefix + lease
	record, found, err := s.tokens.lookup(ctx, jti)
	if err != nil {
		return "", err
	}
	now := s.now().UTC()
	if !found || record.JTI != jti || record.Scopes != ScopeRead || record.RevokedAt != nil ||
		record.UserID == "" || record.ResourceID == "" || record.RepositoryID == "" {
		return "", errTokenRejected
	}
	expiry := record.ExpiresAt
	if maxExpiry := now.Add(RunnerCheckoutLifetime); maxExpiry.Before(expiry) {
		expiry = maxExpiry
	}
	expiry = expiry.Truncate(time.Second)
	if !expiry.After(now) {
		return "", errTokenRejected
	}
	return s.IssueForUser(record.UserID, s.displayName(ctx, record.ResourceID, record.UserID), jti, ScopeRead, expiry)
}
