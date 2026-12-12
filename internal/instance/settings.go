// Package instance owns instance-wide configuration and one-time bootstrap
// policy shared by the authentication and administration surfaces.
//
// Production instance policy comes from the persistent configuration manager;
// app_metadata setting rows are retained solely for legacy imports and callers
// embedding the old package API. Bootstrap metadata is separate and still
// makes exactly one user the initial administrator under concurrent requests.
package instance

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/Open-VCS/SourceLab/internal/timeutil"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Settings keys in app_metadata. They are deliberately unprefixed so an
// operator can inspect and adjust them with ordinary SQL.
const (
	SettingInstanceName                = "instance_name"
	SettingAllowPublicRegistration     = "allow_public_registration"
	SettingRequireAuthentication       = "require_authentication"
	SettingDefaultRepositoryVisibility = "default_repository_visibility"
)

// bootstrapAdminKey records which user was chosen as the initial administrator.
// Its primary-key uniqueness is the concurrency guard for the one-time seed.
const bootstrapAdminKey = "instance.bootstrap_admin_user_id"

const maxInstanceNameLength = 120

// Settings is the instance-wide configuration exposed by the admin API.
type Settings struct {
	InstanceName                string
	AllowPublicRegistration     bool
	AllowInvitationRegistration bool
	RequireAuthentication       bool
	DefaultRepositoryVisibility string
}

// DefaultSettings preserves the behaviour of deployments that have no settings
// rows yet: public registration stays open, anonymous browsing is allowed, and
// new repositories default to private.
func DefaultSettings() Settings {
	return Settings{
		InstanceName:                instanceconfig.DefaultValue(ConfigInstanceName).(string),
		AllowPublicRegistration:     instanceconfig.DefaultValue(ConfigPublicRegistration).(bool),
		RequireAuthentication:       instanceconfig.DefaultValue(ConfigAuthenticationRequired).(bool),
		DefaultRepositoryVisibility: instanceconfig.DefaultValue(ConfigRepositoryVisibility).(string),
	}
}

// Normalize trims and validates a settings value. The returned value is safe to
// persist and to serve.
func (s Settings) Normalize() (Settings, error) {
	s.InstanceName = strings.TrimSpace(s.InstanceName)
	if s.InstanceName == "" {
		return s, errors.New("instance name must not be empty")
	}
	if len(s.InstanceName) > maxInstanceNameLength {
		return s, fmt.Errorf("instance name must be at most %d characters", maxInstanceNameLength)
	}
	switch s.DefaultRepositoryVisibility {
	case "public", "private":
	default:
		return s, errors.New("default repository visibility must be public or private")
	}
	return s, nil
}

// metadataRow mirrors the shared app_metadata table.
type metadataRow struct {
	Key       string `gorm:"column:key;primaryKey"`
	Value     string `gorm:"column:value"`
	UpdatedAt string `gorm:"column:updated_at"`
}

func (metadataRow) TableName() string { return "app_metadata" }

// LoadSettings reads the known settings rows and fills missing or malformed
// values from DefaultSettings. Callers should not cache the result: settings
// changes take effect on the next request without a restart.
func LoadSettings(ctx context.Context, orm *gorm.DB) (Settings, error) {
	settings := DefaultSettings()
	if orm == nil {
		return settings, errors.New("instance: nil database handle")
	}

	var rows []metadataRow
	keys := []interface{}{
		SettingInstanceName,
		SettingAllowPublicRegistration,
		SettingRequireAuthentication,
		SettingDefaultRepositoryVisibility,
	}
	// clause.IN quotes the `key` identifier for each dialect; KEY is reserved
	// on MySQL/MariaDB and cannot be written bare.
	if err := orm.WithContext(ctx).
		Where(clause.IN{Column: clause.Column{Name: "key"}, Values: keys}).
		Find(&rows).Error; err != nil {
		return settings, fmt.Errorf("instance: load settings: %w", err)
	}
	for _, row := range rows {
		switch row.Key {
		case SettingInstanceName:
			if value := strings.TrimSpace(row.Value); value != "" {
				settings.InstanceName = value
			}
		case SettingAllowPublicRegistration:
			settings.AllowPublicRegistration = parseBool(row.Value, settings.AllowPublicRegistration)
		case SettingRequireAuthentication:
			settings.RequireAuthentication = parseBool(row.Value, settings.RequireAuthentication)
		case SettingDefaultRepositoryVisibility:
			if row.Value == "public" || row.Value == "private" {
				settings.DefaultRepositoryVisibility = row.Value
			}
		}
	}
	return settings, nil
}

// LoadSettingsFromDB is the *sql.DB convenience wrapper used by command wiring.
func LoadSettingsFromDB(ctx context.Context, db *sql.DB) (Settings, error) {
	orm, err := store.OpenGORMFromDB(db)
	if err != nil {
		return DefaultSettings(), fmt.Errorf("instance: %w", err)
	}
	return LoadSettings(ctx, orm)
}

// SaveSettings validates and upserts every setting in one transaction. A
// settings change is visible to subsequent requests immediately because reads
// always hit the database.
func SaveSettings(ctx context.Context, orm *gorm.DB, settings Settings) error {
	if orm == nil {
		return errors.New("instance: nil database handle")
	}
	normalized, err := settings.Normalize()
	if err != nil {
		return err
	}

	now := formatTime(time.Now().UTC())
	rows := []metadataRow{
		{Key: SettingInstanceName, Value: normalized.InstanceName, UpdatedAt: now},
		{Key: SettingAllowPublicRegistration, Value: strconv.FormatBool(normalized.AllowPublicRegistration), UpdatedAt: now},
		{Key: SettingRequireAuthentication, Value: strconv.FormatBool(normalized.RequireAuthentication), UpdatedAt: now},
		{Key: SettingDefaultRepositoryVisibility, Value: normalized.DefaultRepositoryVisibility, UpdatedAt: now},
	}
	return orm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for i := range rows {
			if err := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "key"}},
				DoUpdates: clause.AssignmentColumns([]string{"value", "updated_at"}),
			}).Create(&rows[i]).Error; err != nil {
				return fmt.Errorf("instance: save setting %q: %w", rows[i].Key, err)
			}
		}
		return nil
	})
}

// DefaultRepositoryVisibility is a focused read used on repository creation.
// It returns the default visibility, falling back to "private" on any error so
// a settings read never prevents repository creation.
func DefaultRepositoryVisibility(ctx context.Context, orm *gorm.DB) string {
	settings, err := LoadSettings(ctx, orm)
	if err != nil {
		return DefaultSettings().DefaultRepositoryVisibility
	}
	if settings.DefaultRepositoryVisibility == "public" || settings.DefaultRepositoryVisibility == "private" {
		return settings.DefaultRepositoryVisibility
	}
	return DefaultSettings().DefaultRepositoryVisibility
}

func parseBool(value string, fallback bool) bool {
	parsed, err := strconv.ParseBool(strings.TrimSpace(value))
	if err != nil {
		return fallback
	}
	return parsed
}

func formatTime(t time.Time) string {
	return timeutil.FormatTimestamp(t)
}
