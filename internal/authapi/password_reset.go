package authapi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/Open-VCS/VersionLab/internal/instanceconfig"
	"gorm.io/gorm"
)

// Password reset lookup errors are distinguishable so an operator CLI can
// explain why no account was changed without disclosing stored credentials.
var (
	ErrPasswordResetUserNotFound  = errors.New("account not found")
	ErrPasswordResetAmbiguous     = errors.New("identifier matches more than one account")
	ErrPasswordResetEmptyPassword = errors.New("password must not be empty")
)

// PasswordResetTarget identifies the account whose password was replaced.
type PasswordResetTarget struct {
	ID       string
	Username string
	Email    string
}

// ResetPassword looks up an account by username or email, case-insensitively,
// and replaces its password hash using the same Argon2id parameters as
// registration. Existing browser sessions are invalidated so a reset cannot
// leave an old session authenticated.
//
// The caller owns password collection: this function never handles a password
// read from argv, the environment, or an interactive prompt.
func ResetPassword(ctx context.Context, db *sql.DB, identifier, password string, manager *instanceconfig.Manager) (PasswordResetTarget, error) {
	if db == nil {
		return PasswordResetTarget{}, errors.New("authapi: nil database handle")
	}
	if password == "" {
		return PasswordResetTarget{}, ErrPasswordResetEmptyPassword
	}
	normalized := normalizedIdentity(identifier)
	if normalized == "" {
		return PasswordResetTarget{}, ErrPasswordResetUserNotFound
	}

	orm, err := gormDBFromSQL(db)
	if err != nil {
		return PasswordResetTarget{}, err
	}

	// Limit the read to two rows: one match is a reset target, two or more is
	// ambiguous and must not be resolved by guessing.
	var rows []userRow
	if err := orm.WithContext(ctx).
		Select("id, username, email").
		Where("LOWER(username) = ? OR LOWER(email) = ?", normalized, normalized).
		Limit(2).
		Find(&rows).Error; err != nil {
		return PasswordResetTarget{}, fmt.Errorf("look up account: %w", err)
	}
	switch len(rows) {
	case 0:
		return PasswordResetTarget{}, ErrPasswordResetUserNotFound
	case 1:
	default:
		return PasswordResetTarget{}, ErrPasswordResetAmbiguous
	}

	length, err := ValidateNewPassword(password, manager.MinimumPasswordLength())
	if err != nil {
		return PasswordResetTarget{}, err
	}

	hash, err := HashPassword(password)
	if err != nil {
		return PasswordResetTarget{}, fmt.Errorf("hash password: %w", err)
	}

	target := PasswordResetTarget{
		ID:       rows[0].ID,
		Username: rows[0].Username,
		Email:    rows[0].Email,
	}
	err = orm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := ValidatePasswordLength(length, manager.MinimumPasswordLength()); err != nil {
			return err
		}
		result := tx.Model(&userRow{}).
			Where("id = ?", target.ID).
			Update("password_hash", hash)
		if result.Error != nil {
			return fmt.Errorf("update password hash: %w", result.Error)
		}
		if result.RowsAffected != 1 {
			return fmt.Errorf("update password hash: affected %d rows", result.RowsAffected)
		}
		if err := tx.Where("user_id = ?", target.ID).Delete(&sessionRow{}).Error; err != nil {
			return fmt.Errorf("invalidate sessions: %w", err)
		}
		return nil
	})
	if err != nil {
		return PasswordResetTarget{}, err
	}
	return target, nil
}
