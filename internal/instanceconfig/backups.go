package instanceconfig

import (
	"errors"
	"path/filepath"
	"strings"
	"time"
)

var backupScopes = []string{"database", "full"}
var backupModes = []string{"full", "incremental"}

var backupSettings = []Setting{
	{Key: "backups.enabled", Label: "Enable scheduled backups", Description: "Make a daily backup according to the selected UTC time and scope.", Default: false, Editable: true, Env: []string{"SOURCELAB_BACKUPS_ENABLED"}},
	{Key: "backups.scope", Label: "Backup scope", Description: "Database runs online. Full adds repository workspaces and Lore stores, and requires the offline host runner.", Constraints: "database or full.", Default: "database", Editable: true, Choices: backupScopes, Validate: oneOf(backupScopes...), Env: []string{"SOURCELAB_BACKUPS_SCOPE"}},
	{Key: "backups.mode", Label: "Backup mode", Description: "Full writes a self-contained archive. Incremental writes a deduplicated snapshot to an operator-initialized encrypted restic repository.", Constraints: "full or incremental.", Default: "full", Editable: true, Choices: backupModes, Validate: oneOf(backupModes...), Env: []string{"SOURCELAB_BACKUPS_MODE"}},
	{Key: "backups.restic_password_file", Label: "Restic password mount", Description: "Operator-supplied path to a protected restic password file. Required for incremental mode.", Constraints: "An absolute mounted file path, or empty if incremental backup is not used.", Default: "", Restart: true, Sensitive: true, Validate: validateBackupPasswordPath},
	{Key: "backups.daily_utc", Label: "Daily backup time (UTC)", Description: "Earliest UTC time for the daily backup. A missed day is not replayed.", Constraints: "HH:MM in 24-hour UTC.", Default: "02:00", Editable: true, Validate: validateBackupTime, Env: []string{"SOURCELAB_BACKUPS_DAILY_UTC"}},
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
