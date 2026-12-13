package authapi

import (
	"database/sql"
	"fmt"
	"sync"
	"time"

	"github.com/Open-VCS/SourceLab/internal/store"
	"gorm.io/gorm"
)

// gormCache keeps the transitional *sql.DB -> *gorm.DB binding cheap for hot
// paths such as UserID, which builds a short-lived server per request.
var gormCache sync.Map // map[*sql.DB]*gorm.DB

// The GORM row models below use the shared table names. Timestamps stay as
// strings because the portable schema stores RFC3339 text; this keeps the
// representation readable and writable on every engine. The surrounding record
// types still expose time.Time to the rest of the package.

type userRow struct {
	Appearance   string `gorm:"column:appearance;->"`
	ID           string `gorm:"column:id;primaryKey"`
	Username     string `gorm:"column:username"`
	Email        string `gorm:"column:email"`
	PasswordHash string `gorm:"column:password_hash"`
	IsAdmin      bool   `gorm:"column:is_admin"`
	Suspended    bool   `gorm:"column:suspended"`
	CreatedAt    string `gorm:"column:created_at"`
}

func (userRow) TableName() string { return "users" }

type sessionRow struct {
	ID                 string `gorm:"column:id;primaryKey"`
	UserID             string `gorm:"column:user_id"`
	SessionDigest      string `gorm:"column:session_token"`
	CSRFDigest         string `gorm:"column:csrf_token"`
	CreatedAt          string `gorm:"column:created_at"`
	ExpiresAt          string `gorm:"column:expires_at"`
	LastRotatedAt      string `gorm:"column:last_rotated_at"`
	ExternalIdentityID string
}

func (sessionRow) TableName() string { return "sessions" }

type loreTokenRow struct {
	ID         string  `gorm:"column:id;primaryKey"`
	UserID     string  `gorm:"column:user_id"`
	Name       string  `gorm:"column:name"`
	JTI        string  `gorm:"column:jti"`
	Scopes     string  `gorm:"column:scopes"`
	CreatedAt  string  `gorm:"column:created_at"`
	ExpiresAt  string  `gorm:"column:expires_at"`
	RevokedAt  *string `gorm:"column:revoked_at"`
	LastUsedAt *string `gorm:"column:last_used_at"`
}

func (loreTokenRow) TableName() string { return "lore_tokens" }

// gormDBFromSQL binds GORM to an existing *sql.DB without reopening the pool.
// The store helper recovers the dialect from pools it opened and falls back to
// SQLite for the test/legacy handles it does not own.
func gormDBFromSQL(db *sql.DB) (*gorm.DB, error) {
	if db == nil {
		return nil, fmt.Errorf("authapi: nil database handle")
	}
	if cached, ok := gormCache.Load(db); ok {
		return cached.(*gorm.DB), nil
	}
	orm, err := store.OpenGORMFromDB(db)
	if err != nil {
		return nil, fmt.Errorf("authapi: %w", err)
	}
	actual, _ := gormCache.LoadOrStore(db, orm)
	return actual.(*gorm.DB), nil
}

func mustGormDB(db *sql.DB) *gorm.DB {
	orm, err := gormDBFromSQL(db)
	if err != nil {
		panic(err)
	}
	return orm
}

func parseStoredTime(value string) (time.Time, error) {
	var parsed dbTime
	if err := parsed.parse(value); err != nil {
		return time.Time{}, err
	}
	return parsed.Time, nil
}

func parseNullableStoredTime(value *string) (*time.Time, error) {
	if value == nil {
		return nil, nil
	}
	parsed, err := parseStoredTime(*value)
	if err != nil {
		return nil, err
	}
	return &parsed, nil
}
