package ociregistry

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const (
	credentialPrefix  = "slreg_"
	MaxCredentialDays = 30
)

var (
	ErrCredentialDenied = errors.New("registry credential is invalid or not allowed")
	ErrCredentialInput  = errors.New("invalid registry credential settings")
)

type credentialRow struct {
	ID           string `gorm:"size:36;primaryKey"`
	RepositoryID string `gorm:"not null;size:36;index:idx_oci_credentials_repo_created,priority:1"`
	UserID       string `gorm:"not null;size:36;index"`
	Name         string `gorm:"not null;size:100"`
	Digest       string `gorm:"not null;size:64;uniqueIndex"`
	MayPush      bool   `gorm:"not null"`
	CreatedAt    int64  `gorm:"not null;index:idx_oci_credentials_repo_created,priority:2"`
	ExpiresAt    int64  `gorm:"not null"`
	RevokedAt    int64  `gorm:"not null;default:0"`
}

func (credentialRow) TableName() string { return "repository_registry_credentials" }

// SchemaModels declares registry data in the application's normal database
// migration and restore inventory. The OCI object store is separate.
func SchemaModels() []any { return []any{&credentialRow{}} }

type CredentialInfo struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	MayPush   bool       `json:"may_push"`
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt time.Time  `json:"expires_at"`
	RevokedAt *time.Time `json:"revoked_at"`
}

func (c credentialRow) info() CredentialInfo {
	item := CredentialInfo{ID: c.ID, Name: c.Name, MayPush: c.MayPush,
		CreatedAt: time.Unix(c.CreatedAt, 0).UTC(), ExpiresAt: time.Unix(c.ExpiresAt, 0).UTC()}
	if c.RevokedAt > 0 {
		value := time.Unix(c.RevokedAt, 0).UTC()
		item.RevokedAt = &value
	}
	return item
}

type NewCredential struct {
	Name string `json:"name"`
	Days int    `json:"expires_in_days"`
	Push bool   `json:"may_push"`
}

type IssuedCredential struct {
	CredentialInfo
	Secret string `json:"secret"`
}

func registryDigest(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

func credentialDB(ctx context.Context, db *gorm.DB) *gorm.DB {
	// Avoid recording credential lookup and creation arguments even though
	// they contain only digests, not the secret returned to the operator.
	return db.WithContext(ctx).Session(&gorm.Session{Logger: logger.Discard})
}

// CreateCredential is called inside the repository's audited management
// transaction. Recheck basic access here as well so a credential cannot have
// more authority than the active account that created it.
func CreateCredential(ctx context.Context, db *gorm.DB, repositoryID, userID string, request NewCredential, now time.Time) (IssuedCredential, error) {
	name := strings.TrimSpace(request.Name)
	if name == "" || !utf8.ValidString(name) || utf8.RuneCountInString(name) > 100 ||
		strings.ContainsFunc(name, unicode.IsControl) || request.Days < 1 || request.Days > MaxCredentialDays {
		return IssuedCredential{}, ErrCredentialInput
	}
	if userID == "" {
		return IssuedCredential{}, ErrCredentialDenied
	}
	perms, err := allowedRepository(ctx, db, Principal{UserID: userID, MayPush: request.Push}, repositoryID)
	if err != nil {
		return IssuedCredential{}, err
	}
	if !perms.pull || request.Push && !perms.push {
		return IssuedCredential{}, ErrCredentialDenied
	}
	var entropy [32]byte
	if _, err := rand.Read(entropy[:]); err != nil {
		return IssuedCredential{}, err
	}
	secret := credentialPrefix + base64.RawURLEncoding.EncodeToString(entropy[:])
	c := credentialRow{ID: uuid.NewString(), RepositoryID: repositoryID, UserID: userID,
		Name: name, Digest: registryDigest(secret), MayPush: request.Push, CreatedAt: now.Unix(),
		ExpiresAt: now.Add(time.Duration(request.Days) * 24 * time.Hour).Unix()}
	if err := credentialDB(ctx, db).Create(&c).Error; err != nil {
		return IssuedCredential{}, err
	}
	return IssuedCredential{CredentialInfo: c.info(), Secret: secret}, nil
}

// VerifyCredentialFromStore returns a verifier for Docker's Basic token
// exchange. The generated credential ID is the username; a renamed
// SourceLab user never changes the credential or inherits another user's
// credential. A missed lookup, expiry, or revocation denies exchange.
func VerifyCredentialFromStore(db *gorm.DB) VerifyCredential {
	return func(ctx context.Context, id, secret string) (Principal, error) {
		prefix, ok := strings.CutPrefix(secret, credentialPrefix)
		parsed, err := uuid.Parse(id)
		if !ok || len(prefix) != base64.RawURLEncoding.EncodedLen(32) || err != nil || parsed.String() != id {
			return Principal{}, ErrCredentialDenied
		}
		var row credentialRow
		const projection = "c.id, c.repository_id, c.user_id, c.may_push"
		err = credentialDB(ctx, db).Table(credentialRow{}.TableName()+" AS c").Select(projection).
			Joins("JOIN users actor ON actor.id = c.user_id AND actor.suspended = FALSE").
			Joins("JOIN repositories r ON r.id = c.repository_id AND "+visibleRepository).
			Where("c.id = ? AND c.digest = ? AND c.revoked_at = 0 AND c.expires_at > ?", id, registryDigest(secret), time.Now().Unix()).
			Take(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return Principal{}, ErrCredentialDenied
		}
		if err != nil {
			return Principal{}, err
		}
		return Principal{UserID: row.UserID, RepositoryID: row.RepositoryID, MayPush: row.MayPush}, nil
	}
}

// RevokeCredential removes all future exchanges by this credential. It does
// not change the original expiration or affect other repository credentials.
func RevokeCredential(ctx context.Context, db *gorm.DB, repositoryID, id string, now time.Time) (bool, error) {
	result := credentialDB(ctx, db).Model(&credentialRow{}).
		Where("repository_id = ? AND id = ? AND revoked_at = 0", repositoryID, id).
		Update("revoked_at", now.Unix())
	return result.RowsAffected == 1, result.Error
}

// RevokeAccountCredentials is called inside forced account security changes.
func RevokeAccountCredentials(ctx context.Context, db *gorm.DB, userID string, now time.Time) error {
	return credentialDB(ctx, db).Model(&credentialRow{}).
		Where("user_id = ? AND revoked_at = 0", userID).Update("revoked_at", now.Unix()).Error
}

// ListCredentials projects non-secret metadata. Use forward pagination
// through the caller-validated limit and offset.
func ListCredentials(ctx context.Context, db *gorm.DB, repositoryID string, limit, offset int) ([]CredentialInfo, error) {
	var rows []credentialRow
	err := credentialDB(ctx, db).Select("id", "name", "may_push", "created_at", "expires_at", "revoked_at").
		Where("repository_id = ?", repositoryID).Order("created_at DESC, id DESC").
		Limit(limit).Offset(offset).Find(&rows).Error
	if err != nil {
		return nil, err
	}
	items := make([]CredentialInfo, 0, len(rows))
	for _, row := range rows {
		items = append(items, row.info())
	}
	return items, nil
}
