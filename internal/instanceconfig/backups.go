package instanceconfig

import (
	"errors"
	"path/filepath"
	"strings"
	"time"

	backupsvc "github.com/Open-VCS/SourceLab/internal/backup"
)

var backupScopes = []string{"database", "full"}
var backupModes = []string{"full", "incremental"}
var backupCompressionFormats = []string{"gzip", "xz"}
var backupCompressionLevels = []string{"fast", "balanced", "maximum"}
var backupFrequencies = []string{"daily", "weekly", "monthly"}
var backupWeekdays = []string{"monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"}

var backupSettings = []Setting{
	{Key: "backups.enabled", Label: "Enable additional scheduled backups", Description: "Run this schedule separately from the automatic database backups.", Default: false, Editable: true, Env: []string{"SOURCELAB_BACKUPS_ENABLED"}},
	{Key: "backups.scope", Label: "Backup scope", Description: "Database runs online. Full adds repository workspaces and Lore stores, and requires the offline host runner.", Constraints: "database or full.", Default: "database", Editable: true, Choices: backupScopes, Validate: oneOf(backupScopes...), Env: []string{"SOURCELAB_BACKUPS_SCOPE"}},
	{Key: "backups.mode", Label: "Backup mode", Description: "Full writes a self-contained compressed tar archive. Incremental writes a deduplicated snapshot to an operator-initialized encrypted restic repository.", Constraints: "full or incremental.", Default: "full", Editable: true, Choices: backupModes, Validate: oneOf(backupModes...), Env: []string{"SOURCELAB_BACKUPS_MODE"}},
	{Key: "backups.full_compression", Label: "Full archive format", Description: "Choose gzip (.tar.gz) for faster backups and broad compatibility, or XZ (.tar.xz) for denser compression at the cost of CPU and time. Only used in full archive mode.", Constraints: "gzip or xz.", Default: "gzip", Editable: true, Choices: backupCompressionFormats, Validate: oneOf(backupCompressionFormats...), Env: []string{"SOURCELAB_BACKUPS_FULL_COMPRESSION"}},
	{Key: "backups.full_compression_level", Label: "Full archive compression preset", Description: "Fast favours backup speed, Balanced trades speed for size, and Maximum favours smaller archives. Only used in full archive mode.", Constraints: "fast, balanced or maximum.", Default: "balanced", Editable: true, Choices: backupCompressionLevels, Validate: oneOf(backupCompressionLevels...), Env: []string{"SOURCELAB_BACKUPS_FULL_COMPRESSION_LEVEL"}},
	{Key: "backups.full_keep", Label: "Full archives to keep", Description: "Keep the newest verified scheduled full archives for this destination and backup scope. Older managed archives are removed only after a new archive verifies. Has no effect on incremental snapshots or manually created archives.", Constraints: "0 keeps all; otherwise 1–10000 archives.", Default: int64(0), Editable: true, Validate: integerRange(0, 10000), Env: []string{"SOURCELAB_BACKUPS_FULL_KEEP"}},
	{Key: "backups.restic_password_file", Label: "Restic password mount", Description: "Operator-supplied path to a protected restic password file. Required for incremental mode.", Constraints: "An absolute mounted file path, or empty if incremental backup is not used.", Default: "", Restart: true, Sensitive: true, Validate: validateBackupPasswordPath},
	{Key: "backups.restic_b2_repository", Label: "Backblaze B2 backup repository", Description: "Use an initialized encrypted restic repository in a private B2 bucket for this incremental schedule. Leave empty for local storage.", Constraints: "s3:https://s3.<region>.backblazeb2.com/<private-bucket>[/prefix], or empty.", Default: "", Restart: true, DeploymentReason: "The operator must provision a private bucket and supply its application key.", Validate: func(v any) error { return backupsvc.ValidateResticB2Repository(v.(string)) }, Env: []string{"SOURCELAB_BACKUPS_RESTIC_B2_REPOSITORY"}},
	{Key: "backups.restic_b2_key_file", Label: "Backblaze B2 application key mount", Description: "Operator-mounted owner-only JSON file containing the B2 key ID and application key. Never type the credentials into the UI.", Constraints: "A canonical absolute file path, or empty for local storage.", Default: "", Restart: true, Sensitive: true, Validate: validateBackupPasswordPath, Env: []string{"SOURCELAB_BACKUPS_RESTIC_B2_KEY_FILE"}},

	{Key: "backups.frequency", Label: "Backup frequency", Description: "Choose how often to run the backup. A missed scheduled UTC date is not replayed.", Constraints: "daily, weekly or monthly.", Default: "daily", Editable: true, Choices: backupFrequencies, Validate: oneOf(backupFrequencies...), Env: []string{"SOURCELAB_BACKUPS_FREQUENCY"}},
	{Key: "backups.weekday", Label: "Weekly backup day", Description: "Day of the week for weekly backups (UTC). Not used for daily or monthly schedules.", Constraints: "Monday through Sunday.", Default: "sunday", Editable: true, Choices: backupWeekdays, Validate: oneOf(backupWeekdays...), Env: []string{"SOURCELAB_BACKUPS_WEEKDAY"}},
	{Key: "backups.month_day", Label: "Monthly backup day", Description: "Day of the month for monthly backups (UTC). Shorter months use their last day.", Constraints: "1–31.", Default: int64(1), Editable: true, Validate: integerRange(1, 31), Env: []string{"SOURCELAB_BACKUPS_MONTH_DAY"}},
	{Key: "backups.daily_utc", Label: "Backup time (UTC)", Description: "Earliest UTC time to run on the scheduled day, regardless of frequency.", Constraints: "HH:MM in 24-hour UTC.", Default: "02:00", Editable: true, Validate: validateBackupTime, Env: []string{"SOURCELAB_BACKUPS_DAILY_UTC"}},
	{Key: "backups.storage_root", Label: "Backup mount", Description: "Operator-provisioned directory for scheduled archives. Mount it into Docker before enabling backups.", Constraints: "An absolute directory path.", Default: "/backups", Restart: true, DeploymentReason: "The host must provision and mount this directory. Keeping the mount operator-managed prevents backups from writing to other host paths.", Validate: validateBackupRoot, Env: []string{"SOURCELAB_BACKUPS_STORAGE_ROOT"}},
	{Key: "backups.destination", Label: "Backup destination", Description: "Existing directory inside the operator-provisioned backup mount. Use . for the mount itself.", Constraints: "A relative path with no parent references.", Default: ".", Editable: true, Validate: validateBackupDestination, Env: []string{"SOURCELAB_BACKUPS_DESTINATION"}},
}

func validateBackupTime(v any) error {
	raw := v.(string)
	t, err := time.Parse("15:04", raw)
	if err != nil || t.Format("15:04") != raw {
		return errors.New("must be a UTC time in HH:MM")
	}
	return nil
}

func validateBackupRoot(v any) error {
	raw := v.(string)
	if !filepath.IsAbs(raw) || raw == string(filepath.Separator) || filepath.Clean(raw) != raw || strings.ContainsAny(raw, "\x00\r\n") {
		return errors.New("must be a canonical absolute directory other than the file system root")
	}
	return nil
}

func validateBackupDestination(v any) error {
	raw := v.(string)
	if raw == "" || filepath.IsAbs(raw) || filepath.VolumeName(raw) != "" || raw == ".." ||
		strings.HasPrefix(raw, ".."+string(filepath.Separator)) || filepath.Clean(raw) != raw || strings.ContainsAny(raw, "\\\x00\r\n") {
		return errors.New("must be a directory relative to the backup mount")
	}
	return nil
}

func validateBackupPasswordPath(v any) error {
	raw := v.(string)
	if raw != "" && (!filepath.IsAbs(raw) || filepath.Clean(raw) != raw || strings.ContainsAny(raw, "\x00\r\n")) {
		return errors.New("must be a canonical absolute path")
	}
	return nil
}

func validateBackupResticB2(values map[string]any) error {
	str := func(key string) string { value, _ := values[key].(string); return value }
	return (backupsvc.Policy{
		Mode:               backupsvc.Mode(str("backups.mode")),
		ResticPasswordFile: str("backups.restic_password_file"),
		ResticB2Repository: str("backups.restic_b2_repository"),
		ResticB2KeyFile:    str("backups.restic_b2_key_file"),
	}).ValidateResticB2()
}
