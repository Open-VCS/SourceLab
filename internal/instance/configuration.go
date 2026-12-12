package instance

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/Open-VCS/VersionLab/internal/instanceconfig"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	ConfigInstanceName           = "instance.name"
	ConfigPublicRegistration     = "authentication.allow_public_registration"
	ConfigAuthenticationRequired = "authentication.require_authentication"
	ConfigRepositoryVisibility   = "repositories.default_visibility"
	tomlImportedKey              = "instance.toml_config_imported"
)

var legacyPolicyKeys = map[string]string{
	SettingInstanceName:                ConfigInstanceName,
	SettingAllowPublicRegistration:     ConfigPublicRegistration,
	SettingRequireAuthentication:       ConfigAuthenticationRequired,
	SettingDefaultRepositoryVisibility: ConfigRepositoryVisibility,
}

// Policy is the runtime projection of the one authoritative configuration.
// The nil-manager branch supports embedded callers of the old package APIs;
// the VersionLab executable always supplies a manager after startup migration.
func Policy(ctx context.Context, orm *gorm.DB, manager *instanceconfig.Manager) (Settings, error) {
	if manager == nil {
		return LoadSettings(ctx, orm)
	}
	values := manager.Values()
	name, nameOK := values[ConfigInstanceName].(string)
	invites, _ := values[instanceconfig.AllowInvitationRegistrationKey].(bool)
	registration, regOK := values[ConfigPublicRegistration].(bool)
	requireAuth, authOK := values[ConfigAuthenticationRequired].(bool)
	visibility, visibilityOK := values[ConfigRepositoryVisibility].(string)
	if !nameOK || !regOK || !authOK || !visibilityOK {
		return Settings{}, errors.New("instance policy schema is incomplete")
	}
	return Settings{
		InstanceName:                name,
		AllowPublicRegistration:     registration,
		AllowInvitationRegistration: invites,
		RequireAuthentication:       requireAuth,
		DefaultRepositoryVisibility: visibility,
	}, nil
}

// LegacyConfigSeed reads only explicit administrator settings, once. It never
// copies bootstrap or account metadata or fills absent rows with old defaults.
// TOML reconciliation uses these values only for keys missing from the file.
func LegacyConfigSeed(ctx context.Context, orm *gorm.DB) (values map[string]any, imported bool, err error) {
	if orm == nil {
		return nil, false, errors.New("instance: nil database handle")
	}
	var marker metadataRow
	err = orm.WithContext(ctx).Where(clause.Eq{
		Column: clause.Column{Name: "key"}, Value: tomlImportedKey,
	}).Take(&marker).Error
	if err == nil {
		return nil, true, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, fmt.Errorf("instance: inspect TOML migration marker: %w", err)
	}

	keys := make([]any, 0, len(legacyPolicyKeys))
	for key := range legacyPolicyKeys {
		keys = append(keys, key)
	}
	var rows []metadataRow
	if err := orm.WithContext(ctx).Where(clause.IN{
		Column: clause.Column{Name: "key"}, Values: keys,
	}).Find(&rows).Error; err != nil {
		return nil, false, fmt.Errorf("instance: read legacy configuration: %w", err)
	}
	values = make(map[string]any, len(rows))
	for _, row := range rows {
		key := legacyPolicyKeys[row.Key]
		switch row.Key {
		case SettingAllowPublicRegistration, SettingRequireAuthentication:
			value, err := strconv.ParseBool(strings.TrimSpace(row.Value))
			if err != nil {
				return nil, false, fmt.Errorf("invalid legacy setting %s; correct that database value before starting", key)
			}
			values[key] = value
		default:
			values[key] = strings.TrimSpace(row.Value)
		}
	}
	return values, false, nil
}

// MarkConfigImported is called only after successful TOML reconciliation. The
// old rows are retained as rollback evidence, not live settings. If startup is
// interrupted before marking, reconciliation is safe to retry: existing TOML
// values always take priority over a DB seed.
func MarkConfigImported(ctx context.Context, orm *gorm.DB) error {
	marker := metadataRow{Key: tomlImportedKey, Value: "1", UpdatedAt: formatTime(time.Now())}
	if err := orm.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&marker).Error; err != nil {
		return fmt.Errorf("instance: record TOML migration marker: %w", err)
	}
	return nil
}
