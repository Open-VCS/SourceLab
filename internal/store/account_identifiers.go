package store

import (
	"errors"
	"strings"
	"time"

	"github.com/Open-VCS/VersionLab/internal/accountnamespace"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const accountIdentifierLockKey = "account_identifier_write_lock"

var ErrAccountIdentifierTaken = errors.New("account identifier is unavailable")

// LockAccountIdentifiers serializes writes to the login namespace. Take it
// before any ordinary reads in the transaction (including account lookups),
// so InnoDB readers take their snapshot only after acquiring the lock.
func LockAccountIdentifiers(tx *gorm.DB) error {
	row := appMetadataModel{Key: accountIdentifierLockKey, Value: "", UpdatedAt: time.Now().UTC().Format(time.RFC3339Nano)}
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
		return err
	}
	// An UPDATE takes the account-namespace lock on every supported engine.
	// GORM quotes the reserved MySQL key identifier.
	return tx.Model(&appMetadataModel{}).Where(&appMetadataModel{Key: row.Key}).UpdateColumn("updated_at", row.UpdatedAt).Error
}

// CheckAccountIdentifierWrite must run after LockAccountIdentifiers in the
// same transaction. Legacy email indexes can be case-sensitive, and a login
// email must not collide with another account's username either.
func CheckAccountIdentifierWrite(tx *gorm.DB, id, email, newUsername string) error {
	aliasQuery := tx.Model(&UsernameAlias{}).Select("user_id").Where("name_key IN ?", []string{accountnamespace.AliasKey(email), accountnamespace.AliasKey(newUsername)})
	if id != "" {
		aliasQuery = aliasQuery.Where("user_id <> ?", id)
	}
	var alias UsernameAlias
	if err := aliasQuery.Take(&alias).Error; err == nil {
		return ErrAccountIdentifierTaken
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	query := tx.Table("users").Select("id")
	if id != "" {
		query = query.Where("id <> ?", id)
	}
	if newUsername != "" {
		query = query.Where("(LOWER(email) = ? OR LOWER(username) = ? OR LOWER(email) = ?)", email, email, strings.ToLower(strings.TrimSpace(newUsername)))
	} else {
		query = query.Where("(LOWER(email) = ? OR LOWER(username) = ?)", email, email)
	}
	var found struct{ ID string }
	switch err := query.Take(&found).Error; {
	case errors.Is(err, gorm.ErrRecordNotFound):
		return nil
	case err != nil:
		return err
	default:
		return ErrAccountIdentifierTaken
	}
}
