package authapi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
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
	db *gorm.DB,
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
	row := loreTokenRow{
		ID:        record.id,
		UserID:    record.userID,
		Name:      record.name,
		JTI:       record.jti,
		Scopes:    record.scopes,
		CreatedAt: formatDBTime(record.createdAt),
		ExpiresAt: formatDBTime(record.expiresAt),
	}
	if err := db.WithContext(ctx).Create(&row).Error; err != nil {
		return loreTokenRecord{}, err
	}
	return record, nil
}

// listLoreTokenRecords lists a user's non-revoked token metadata, newest first.
func listLoreTokenRecords(ctx context.Context, db *gorm.DB, userID string) ([]loreTokenRecord, error) {
	var rows []loreTokenRow
	if err := db.WithContext(ctx).
		Where("user_id = ? AND revoked_at IS NULL", userID).
		Order("created_at DESC").
		Find(&rows).Error; err != nil {
		return nil, err
	}

	records := make([]loreTokenRecord, 0, len(rows))
	for _, row := range rows {
		record, err := loreTokenRecordFromRow(row)
		if err != nil {
			return nil, err
		}
		records = append(records, record)
	}
	return records, nil
}

// revokeLoreTokenRecord revokes an owned token. Repeated revocations succeed
// without changing the original revocation timestamp.
func revokeLoreTokenRecord(ctx context.Context, db *gorm.DB, id, userID string, now time.Time) error {
	var row loreTokenRow
	err := db.WithContext(ctx).
		Select("revoked_at").
		Where("id = ? AND user_id = ?", id, userID).
		Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return errLoreTokenNotFound
	}
	if err != nil {
		return err
	}
	if row.RevokedAt != nil {
		return nil
	}

	return db.WithContext(ctx).
		Model(&loreTokenRow{}).
		Where("id = ? AND user_id = ? AND revoked_at IS NULL", id, userID).
		Update("revoked_at", formatDBTime(now)).Error
}

// findActiveLoreTokenByJTI returns a persisted token that has neither been
// revoked nor expired. Expiry is compared in Go because the timestamp text
// column is not safely ordered for mixed fractional-second precision.
func findActiveLoreTokenByJTI(ctx context.Context, db *gorm.DB, jti string, now time.Time) (loreTokenRecord, bool, error) {
	var row loreTokenRow
	err := db.WithContext(ctx).
		Where("jti = ? AND revoked_at IS NULL", jti).
		Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return loreTokenRecord{}, false, nil
	}
	if err != nil {
		return loreTokenRecord{}, false, err
	}
	record, err := loreTokenRecordFromRow(row)
	if err != nil {
		return loreTokenRecord{}, false, err
	}
	if !record.expiresAt.After(now) {
		return loreTokenRecord{}, false, nil
	}
	return record, true, nil
}

// LoreTokenVerifier is the reusable verification seam for Lore transport work.
// It checks the VersionLab signature, required claims, revocation state, expiry,
// and persisted scope. Stock Lore does not understand these claims, so callers
// must translate or authorize from this result rather than forwarding the raw
// token unchanged.
type LoreTokenVerifier struct {
	DB     *sql.DB
	Secret string
	Now    func() time.Time
}

// Verify returns the VersionLab user ID for a valid, active, sufficiently
// scoped managed Lore token.
func (v LoreTokenVerifier) Verify(ctx context.Context, token, requiredScope string) (string, error) {
	if v.DB == nil {
		return "", errors.New("token store unavailable")
	}
	orm, err := gormDBFromSQL(v.DB)
	if err != nil {
		return "", err
	}
	now := time.Now().UTC()
	if v.Now != nil {
		now = v.Now().UTC()
	}

	claims, err := VerifyManagedToken(v.Secret, token, now)
	if err != nil {
		return "", err
	}
	persisted, ok, err := findActiveLoreTokenByJTI(ctx, orm, claims.JTI, now)
	if err != nil {
		return "", fmt.Errorf("token lookup failed: %w", err)
	}
	if !ok {
		return "", errors.New("token revoked or expired")
	}
	// Bind the signed claims to the persisted record so a token cannot be
	// accepted against another user's or another token's row.
	if persisted.jti != claims.JTI || persisted.userID != claims.Subject {
		return "", errors.New("token subject mismatch")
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

func loreTokenRecordFromRow(row loreTokenRow) (loreTokenRecord, error) {
	createdAt, err := parseStoredTime(row.CreatedAt)
	if err != nil {
		return loreTokenRecord{}, err
	}
	expiresAt, err := parseStoredTime(row.ExpiresAt)
	if err != nil {
		return loreTokenRecord{}, err
	}
	revokedAt, err := parseNullableStoredTime(row.RevokedAt)
	if err != nil {
		return loreTokenRecord{}, err
	}
	lastUsedAt, err := parseNullableStoredTime(row.LastUsedAt)
	if err != nil {
		return loreTokenRecord{}, err
	}
	return loreTokenRecord{
		id:         row.ID,
		userID:     row.UserID,
		name:       row.Name,
		jti:        row.JTI,
		scopes:     row.Scopes,
		createdAt:  createdAt,
		expiresAt:  expiresAt,
		revokedAt:  revokedAt,
		lastUsedAt: lastUsedAt,
	}, nil
}
