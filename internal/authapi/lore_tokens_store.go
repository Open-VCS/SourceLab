package authapi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

var errLoreTokenNotFound = errors.New("Lore token not found")

type loreTokenRecord struct {
	id         string
	userID     string
	name       string
	jti        string
	scopes     string
	createdAt  time.Time
	expiresAt  time.Time
	revokedAt  *time.Time
	lastUsedAt *time.Time
}

// createLoreTokenRecord persists token metadata without retaining the raw JWT.
func createLoreTokenRecord(
	ctx context.Context,
	db *sql.DB,
	userID, name, jti, scopes string,
	expiresAt time.Time,
) (loreTokenRecord, error) {
	now := time.Now().UTC()
	record := loreTokenRecord{
		id:        uuid.NewString(),
		userID:    userID,
		name:      name,
		jti:       jti,
		scopes:    scopes,
		createdAt: now,
		expiresAt: expiresAt.UTC(),
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO lore_tokens
			(id, user_id, name, jti, scopes, created_at, expires_at, revoked_at, last_used_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, NULL, NULL)`,
		record.id,
		record.userID,
		record.name,
		record.jti,
		record.scopes,
		formatDBTime(record.createdAt),
		formatDBTime(record.expiresAt),
	); err != nil {
		return loreTokenRecord{}, err
	}
	return record, nil
}

// listLoreTokenRecords lists a user's non-revoked token metadata, newest first.
func listLoreTokenRecords(ctx context.Context, db *sql.DB, userID string) ([]loreTokenRecord, error) {
	rows, err := db.QueryContext(ctx,
		`SELECT id, user_id, name, jti, scopes, created_at, expires_at, revoked_at, last_used_at
		 FROM lore_tokens
		 WHERE user_id = ? AND revoked_at IS NULL
		 ORDER BY created_at DESC`,
		userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var records []loreTokenRecord
	for rows.Next() {
		record, err := scanLoreTokenRecord(rows)
		if err != nil {
			return nil, err
		}
		records = append(records, record)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return records, nil
}

// revokeLoreTokenRecord revokes an owned token. Repeated revocations succeed
// without changing the original revocation timestamp.
func revokeLoreTokenRecord(ctx context.Context, db *sql.DB, id, userID string, now time.Time) error {
	var revokedAt dbNullTime
	err := db.QueryRowContext(ctx,
		`SELECT revoked_at FROM lore_tokens WHERE id = ? AND user_id = ? LIMIT 1`,
		id,
		userID,
	).Scan(&revokedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return errLoreTokenNotFound
	}
	if err != nil {
		return err
	}
	if revokedAt.Valid {
		return nil
	}

	_, err = db.ExecContext(ctx,
		`UPDATE lore_tokens SET revoked_at = ?
		 WHERE id = ? AND user_id = ? AND revoked_at IS NULL`,
		formatDBTime(now),
		id,
		userID,
	)
	return err
}

// findActiveLoreTokenByJTI returns a persisted token that has neither been
// revoked nor expired. Expiry is compared in Go because the timestamp text
// column is not safely ordered for mixed fractional-second precision.
func findActiveLoreTokenByJTI(ctx context.Context, db *sql.DB, jti string, now time.Time) (loreTokenRecord, bool, error) {
	row := db.QueryRowContext(ctx,
		`SELECT id, user_id, name, jti, scopes, created_at, expires_at, revoked_at, last_used_at
		 FROM lore_tokens
		 WHERE jti = ? AND revoked_at IS NULL
		 LIMIT 1`,
		jti,
	)
	record, err := scanLoreTokenRecord(row)
	if errors.Is(err, sql.ErrNoRows) {
		return loreTokenRecord{}, false, nil
	}
	if err != nil {
		return loreTokenRecord{}, false, err
	}
	if !record.expiresAt.After(now) {
		return loreTokenRecord{}, false, nil
	}
	return record, true, nil
}

// LoreTokenVerifier is the reusable verification seam for Lore transport work.
// It checks the SourceLab signature, required claims, revocation state, expiry,
// and persisted scope. Stock Lore does not understand these claims, so callers
// must translate or authorize from this result rather than forwarding the raw
// token unchanged.
type LoreTokenVerifier struct {
	DB     *sql.DB
	Secret string
	Now    func() time.Time
}

// Verify returns the SourceLab user ID for a valid, active, sufficiently
// scoped managed Lore token.
func (v LoreTokenVerifier) Verify(ctx context.Context, token, requiredScope string) (string, error) {
	if v.DB == nil {
		return "", errors.New("token store unavailable")
	}
	now := time.Now().UTC()
	if v.Now != nil {
		now = v.Now().UTC()
	}

	claims, err := VerifyManagedToken(v.Secret, token, now)
	if err != nil {
		return "", err
	}
	persisted, ok, err := findActiveLoreTokenByJTI(ctx, v.DB, claims.JTI, now)
	if err != nil {
		return "", fmt.Errorf("token lookup failed: %w", err)
	}
	if !ok {
		return "", errors.New("token revoked or expired")
	}
	scopes, err := parseLoreScopeSet(persisted.scopes)
	if err != nil {
		return "", errors.New("invalid token scope")
	}
	if !scopes.contains(requiredScope) {
		return "", errors.New("insufficient token scope")
	}
	return claims.Subject, nil
}

type scanner interface {
	Scan(dest ...any) error
}

func scanLoreTokenRecord(row scanner) (loreTokenRecord, error) {
	var (
		record    loreTokenRecord
		createdAt dbTime
		expiresAt dbTime
		revokedAt dbNullTime
		lastUsed  dbNullTime
	)
	if err := row.Scan(
		&record.id,
		&record.userID,
		&record.name,
		&record.jti,
		&record.scopes,
		&createdAt,
		&expiresAt,
		&revokedAt,
		&lastUsed,
	); err != nil {
		return loreTokenRecord{}, err
	}
	record.createdAt = createdAt.Time
	record.expiresAt = expiresAt.Time
	if revokedAt.Valid {
		t := revokedAt.Time
		record.revokedAt = &t
	}
	if lastUsed.Valid {
		t := lastUsed.Time
		record.lastUsedAt = &t
	}
	return record, nil
}

// dbNullTime scans nullable timestamps using the same timestamp shapes as
// dbTime while preserving NULL as invalid.
type dbNullTime struct {
	Time  time.Time
	Valid bool
}

func (d *dbNullTime) Scan(value any) error {
	if value == nil {
		d.Time = time.Time{}
		d.Valid = false
		return nil
	}
	var parsed dbTime
	if err := parsed.Scan(value); err != nil {
		return err
	}
	d.Time = parsed.Time
	d.Valid = true
	return nil
}
