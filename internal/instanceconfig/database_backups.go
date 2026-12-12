package instanceconfig

import (
	"errors"
	"path/filepath"
)

var databaseBackupSettings = []Setting{
	{Key: "database_backups.enabled", Label: "Enable automatic database backups", Description: "Verify a separate database-only backup on the selected schedule while VersionLab runs. Does not include Lore repository data or replace an off-host backup.", Default: true, Editable: true, Env: []string{"VERSIONLAB_DATABASE_BACKUPS_ENABLED"}},
	{Key: "database_backups.frequency", Label: "Backup frequency", Description: "Choose how often the separate database snapshot is made. Missed schedules are not replayed.", Constraints: "daily, weekly, or monthly.", Default: "daily", Editable: true, Choices: backupFrequencies, Validate: oneOf(backupFrequencies...), Env: []string{"VERSIONLAB_DATABASE_BACKUPS_FREQUENCY"}},
	{Key: "database_backups.weekday", Label: "Weekly backup day (UTC)", Description: "Day of the week used for weekly database backups.", Constraints: "A lowercase day of the week.", Default: "monday", Editable: true, Choices: backupWeekdays, Validate: oneOf(backupWeekdays...), Env: []string{"VERSIONLAB_DATABASE_BACKUPS_WEEKDAY"}},
	{Key: "database_backups.month_day", Label: "Monthly backup day (UTC)", Description: "Day of the month used for monthly database backups. The last day is used in shorter months.", Constraints: "1–31.", Default: int64(1), Editable: true, Validate: integerRange(1, 31), Env: []string{"VERSIONLAB_DATABASE_BACKUPS_MONTH_DAY"}},
	{Key: "database_backups.daily_utc", Label: "Backup time (UTC)", Description: "Earliest UTC time to take a database snapshot on a scheduled day.", Constraints: "HH:MM in 24-hour UTC.", Default: "02:00", Editable: true, Validate: validateBackupTime, Env: []string{"VERSIONLAB_DATABASE_BACKUPS_DAILY_UTC"}},
	{Key: "database_backups.full_keep", Label: "Verified database archives to keep", Description: "Keep only the newest verified archives made by this schedule. Older managed archives are removed only after a newer backup verifies.", Constraints: "0 keeps all; otherwise 1–10000 archives.", Default: int64(7), Editable: true, Validate: integerRange(0, 10000), Env: []string{"VERSIONLAB_DATABASE_BACKUPS_FULL_KEEP"}},
	{Key: "database_backups.full_compression", Label: "Archive compression", Description: "Compression used by the separate database archives.", Constraints: "gzip or xz.", Default: "gzip", Editable: true, Choices: backupCompressionFormats, Validate: oneOf(backupCompressionFormats...), Env: []string{"VERSIONLAB_DATABASE_BACKUPS_FULL_COMPRESSION"}},
	{Key: "database_backups.full_compression_level", Label: "Compression level", Description: "Choose between lower CPU usage and smaller archives.", Constraints: "fast, balanced, or maximum.", Default: "balanced", Editable: true, Choices: backupCompressionLevels, Validate: oneOf(backupCompressionLevels...), Env: []string{"VERSIONLAB_DATABASE_BACKUPS_FULL_COMPRESSION_LEVEL"}},
	{Key: "database_backups.storage_root", Label: "Database backup mount", Description: "Empty uses a private database-backups directory beside the configuration. To place backups on another mounted filesystem, configure its absolute path here.", Constraints: "Empty or a canonical absolute directory.", Default: "", Restart: true, DeploymentReason: "External directories must be provisioned and mounted by the instance operator.", Validate: validateDatabaseBackupRoot, Env: []string{"VERSIONLAB_DATABASE_BACKUPS_STORAGE_ROOT"}},
	{Key: "database_backups.destination", Label: "Database backup destination", Description: "Existing directory inside an external backup mount. Use . for the mount itself or with the default local folder.", Constraints: "A relative directory without parent references.", Default: ".", Editable: true, Validate: validateBackupDestination, Env: []string{"VERSIONLAB_DATABASE_BACKUPS_DESTINATION"}},
}

func validateDatabaseBackupRoot(value any) error {
	if value.(string) == "" {
		return nil
	}
	return validateBackupRoot(value)
}

func validateDatabaseBackupSettings(values map[string]any) error {
	root, _ := values["database_backups.storage_root"].(string)
	destination, _ := values["database_backups.destination"].(string)
	if root == "" && destination != "" && destination != "." {
		return errors.New("database_backups.destination must be . when using the default database backup directory")
	}
	if root != "" && !filepath.IsAbs(root) {
		return errors.New("database_backups.storage_root must be an absolute path")
	}
	return nil
}
