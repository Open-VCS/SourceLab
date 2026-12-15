package backup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type Policy struct {
	Enabled            bool
	Scope              Scope
	Mode               Mode
	FullKeep           int
	ResticPasswordFile string
	ResticB2Repository string
	ResticB2KeyFile    string
	Frequency          string
	Weekday            string
	MonthDay           int
	DailyUTC           string
	StorageRoot        string
	Destination        string
}

// BackupAttemptActivity is a sample of the runner lock, not an assessment
// of worker health or proof of a successful backup or restore.
type BackupAttemptActivity string

const (
	backupLockHeld    BackupAttemptActivity = "lock_held"
	backupNoRunner    BackupAttemptActivity = "no_runner"
	backupLockUnknown BackupAttemptActivity = "unknown"
)

type ScheduleStatus struct {
	Enabled       bool       `json:"enabled"`
	Scope         Scope      `json:"scope"`
	Mode          Mode       `json:"mode"`
	Runner        string     `json:"runner"`
	Result        string     `json:"result"`
	Message       string     `json:"message"`
	LastAttemptAt *time.Time `json:"last_attempt_at"`
	LastSuccessAt *time.Time `json:"last_success_at"`
	Archive       string     `json:"archive"`
	NextRunAt     *time.Time `json:"next_run_at"`

	ArchivePresence ArchivePresence       `json:"archive_presence,omitempty"`
	AttemptActivity BackupAttemptActivity `json:"attempt_activity,omitempty"`
}

// scheduleJournal is private state, not an admin response. Keeping it next to
// the configuration lets the serving and stopped-container runner agree on
// which slot was attempted, including after restarts.
type scheduleJournal struct {
	LastAttemptAt    *time.Time
	LastSuccessAt    *time.Time
	Archive          string
	Result           string
	Slot             string
	FullArchives     []scheduledFullArchive `json:",omitempty"`
	RetentionWarning bool                   `json:",omitempty"`
}

type Schedule struct {
	Policy    Policy
	StateFile string
	// ArchivePrefix separates cooperating schedules sharing a mount. Blank retains the legacy name.
	ArchivePrefix string
	// PrepareDestination lets the built-in database schedule create its private default directory.
	PrepareDestination func() error
	CreateOptions      CreateOptions
}

func (s Schedule) journal() (scheduleJournal, error) {
	var j scheduleJournal
	b, err := os.ReadFile(s.StateFile)
	if errors.Is(err, os.ErrNotExist) {
		return j, nil
	}
	if err != nil {
		return j, err
	}
	if err := json.Unmarshal(b, &j); err != nil {
		return j, err
	}
	return j, nil
}

func (s Schedule) save(j scheduleJournal) error {
	f, err := os.CreateTemp(filepath.Dir(s.StateFile), ".backup-status-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err := json.NewEncoder(f).Encode(j); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), s.StateFile)
}

// slot returns the first scheduled time on or after the given UTC calendar
// date. Calling after today's time permits a same-day catch-up, not replay.
func (s Schedule) slot(now time.Time) (time.Time, error) {
	at, err := time.Parse("15:04", s.Policy.DailyUTC)
	if err != nil || at.Format("15:04") != s.Policy.DailyUTC {
		return time.Time{}, errors.New("invalid scheduled backup time")
	}
	now = now.UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), at.Hour(), at.Minute(), 0, 0, time.UTC)
	switch s.Policy.Frequency {
	case "", "daily":
		return today, nil
	case "weekly":
		for day := time.Sunday; day <= time.Saturday; day++ {
			if strings.EqualFold(day.String(), s.Policy.Weekday) {
				return today.AddDate(0, 0, (int(day)-int(today.Weekday())+7)%7), nil
			}
		}
		return time.Time{}, errors.New("invalid weekly backup day")
	case "monthly":
		if s.Policy.MonthDay < 1 || s.Policy.MonthDay > 31 {
			return time.Time{}, errors.New("invalid monthly backup day")
		}
		inMonth := func(year int, month time.Month) time.Time {
			last := time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
			return time.Date(year, month, min(last, s.Policy.MonthDay), at.Hour(), at.Minute(), 0, 0, time.UTC)
		}
		date := inMonth(today.Year(), today.Month())
		if date.Day() < today.Day() {
			date = inMonth(today.Year(), today.Month()+1)
		}
		return date, nil
	default:
		return time.Time{}, errors.New("invalid scheduled backup frequency")
	}
}

func (s Schedule) Status(now time.Time) (ScheduleStatus, error) {
	result := ScheduleStatus{Enabled: s.Policy.Enabled, Scope: s.Policy.Scope, Mode: s.Policy.Mode, Runner: "online", Result: "never"}
	if s.Policy.Scope == ScopeFull {
		result.Runner = "offline_host"
	}
	j, err := s.journal()
	if err != nil {
		return result, errors.New("could not read scheduled backup status")
	}
	if j.Result == "running" {
		result.AttemptActivity = observeRunLock(s.StateFile + ".run.lock")
		// A worker can finish between the first journal read and the lock
		// sample. Do not report a completed backup as an abandoned attempt.
		if result.AttemptActivity == backupNoRunner {
			latest, err := s.journal()
			if err != nil {
				return result, errors.New("could not read scheduled backup status")
			}
			if latest.Result != "running" {
				j, result.AttemptActivity = latest, ""
			} else if latest.Slot != j.Slot {
				j, result.AttemptActivity = latest, backupLockUnknown
			}
		}
	}
	result.LastAttemptAt, result.LastSuccessAt, result.Archive = j.LastAttemptAt, j.LastSuccessAt, j.Archive
	result.ArchivePresence = s.verifiedArchivePresence(j)
	if j.Result != "" {
		result.Result = j.Result
	}
	switch result.Result {
	case "running":
		result.Message = "Backup started; no verified completion has been recorded."
		if result.AttemptActivity == backupNoRunner {
			result.Message = "No runner holds the backup lock and no completion was recorded for this attempt. Check the server or host runner logs."
		}
	case "failed":
		result.Message = "Backup did not finish and verify. Check the server or host runner logs."
	case "verified":
		result.Message = "The latest scheduled backup passed verification."
		if j.RetentionWarning {
			result.Message += " Older archives could not all be removed; check the backup runner logs."
		}
		if s.Policy.Scope == ScopeDatabase && s.CreateOptions.PackageRoot != "" {
			result.Message += " External package payloads require a full archive."
		}
	}
	if s.Policy.Enabled {
		due, err := s.slot(now)
		if err != nil {
			return result, err
		}
		if j.Slot == due.Format(time.DateOnly) {
			due, err = s.slot(due.AddDate(0, 0, 1))
			if err != nil {
				return result, err
			}
		}
		result.NextRunAt = &due
	}
	return result, nil
}

func (s Schedule) Due(now time.Time, runner Scope) (bool, error) {
	if !s.Policy.Enabled || s.Policy.Scope != runner {
		return false, nil
	}
	due, err := s.slot(now)
	if err != nil {
		return false, err
	}
	j, err := s.journal()
	if err != nil {
		return false, errors.New("could not read scheduled backup status")
	}
	if now.Before(due) || j.Slot == due.Format(time.DateOnly) {
		return false, nil
	}
	return true, nil
}

// destination requires an existing, private-enough operator-created directory.
// The mount and every component below it must be actual directories. SourceLab
// must not have an untrusted local user with permission to replace components.
func (s Schedule) destination() (string, error) {
	base := s.Policy.StorageRoot
	rel := s.Policy.Destination
	if !filepath.IsAbs(base) || base == string(filepath.Separator) || filepath.Clean(base) != base ||
		rel == "" || filepath.IsAbs(rel) || filepath.VolumeName(rel) != "" || filepath.Clean(rel) != rel ||
		rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || strings.ContainsAny(rel, "\\\x00\r\n") {
		return "", errors.New("invalid scheduled backup destination")
	}
	real, err := filepath.EvalSymlinks(base)
	if err != nil || real != base {
		return "", errors.New("backup mount must exist and must not contain symlinks")
	}
	dest := filepath.Join(base, rel)
	current := base
	components := strings.Split(rel, string(filepath.Separator))
	for _, name := range append([]string{""}, components...) {
		if name != "" && name != "." {
			current = filepath.Join(current, name)
		}
		info, err := os.Lstat(current)
		if err != nil || !info.IsDir() || info.Mode().Perm()&0o022 != 0 {
			return "", errors.New("scheduled backup directory must exist, not be a symlink, and not allow group or other users to write")
		}
	}
	if root := s.CreateOptions.PackageRoot; root != "" && (pathWithin(dest, root) || pathWithin(root, dest)) {
		return "", errors.New("backup destination must not overlap the filesystem package store")
	}
	for _, root := range s.CreateOptions.Roots {
		rootPath, err := filepath.Abs(root.Path)
		if err != nil {
			return "", errors.New("invalid repository or Lore storage root")
		}
		resolved, err := filepath.EvalSymlinks(rootPath)
		if err == nil {
			rootPath = resolved
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		if pathWithin(dest, rootPath) || pathWithin(rootPath, dest) {
			return "", errors.New("backup destination must not overlap the repository or Lore stores")
		}
	}
	return dest, nil
}

// Preflight checks paths and native dump tools before a host runner stops the
// service. It does not write an archive or reserve the scheduled slot.
func (s Schedule) Preflight(ctx context.Context, runner Scope) error {
	dest, err := s.selectedDestination()
	if err != nil {
		return err
	}
	opts := s.CreateOptions
	preflightDir := dest
	if s.Policy.ResticB2Repository != "" {
		preflightDir = filepath.Dir(s.StateFile)
	}
	opts.Scope, opts.OutputPath, opts.DryRun = runner, filepath.Join(preflightDir, ".sourcelab-backup-preflight"+opts.CompressionFormat.Extension()), true
	if runner == ScopeDatabase {
		opts.Roots = nil
	}
	if _, err = Create(ctx, opts); err != nil {
		return err
	}
	if s.Policy.Mode == ModeIncremental {
		if err := checkIncrementalPackageInputs(ctx, opts, runner); err != nil {
			return err
		}
		return s.incrementalPreflight(ctx, dest)
	}
	return nil
}

// Try claims at most one attempt per scheduled UTC date across restarts and cooperating
// processes. It succeeds only after re-reading and verifying the published
// archive. Configured full archive retention runs only after verified success
// has been persisted, and never applies to incremental or unmanaged archives.
func (s Schedule) Try(ctx context.Context, now time.Time, runner Scope) (bool, error) {
	if due, err := s.Due(now, runner); !due || err != nil {
		return false, err
	}
	unlock, err := Lock(s.StateFile + ".run.lock")
	if errors.Is(err, ErrBusy) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer unlock()
	if due, err := s.Due(now, runner); !due || err != nil {
		return false, err
	}
	now = now.UTC()
	j, err := s.journal()
	if err != nil {
		return false, err
	}
	j.Slot, j.LastAttemptAt, j.Result = now.Format(time.DateOnly), &now, "running"
	j.RetentionWarning = false
	if err := s.save(j); err != nil {
		return false, err
	}

	opts := s.CreateOptions
	opts.Scope = runner
	if runner == ScopeDatabase {
		opts.Roots = nil
	}
	var newArchive *scheduledFullArchive
	resultErr := func() error {
		if s.PrepareDestination != nil {
			if err := s.PrepareDestination(); err != nil {
				return err
			}
		}
		dest, err := s.selectedDestination()
		if err != nil {
			return err
		}
		if s.Policy.Mode == ModeIncremental {
			id, err := s.incremental(ctx, runner, dest)
			if err != nil {
				return err
			}
			finished := time.Now().UTC()
			j.Archive, j.LastSuccessAt, j.Result = id, &finished, "verified"
			return nil
		}
		if s.Policy.Mode != "" && s.Policy.Mode != ModeFull {
			return errors.New("unsupported scheduled backup mode")
		}
		prefix := s.ArchivePrefix
		if prefix == "" {
			prefix = "sourcelab"
		}
		if !validArchivePrefix(prefix) {
			return errors.New("invalid scheduled archive prefix")
		}
		name := fmt.Sprintf("%s-%s-%s%s", prefix, runner, now.Format("20060102T150405Z"), opts.CompressionFormat.Extension())
		opts.OutputPath = filepath.Join(dest, name)
		if _, err := Create(ctx, opts); err != nil {
			return err
		}
		manifest, err := Verify(ctx, opts.OutputPath)
		if err != nil {
			return err
		}
		if manifest.Scope != runner {
			return errors.New("verified archive has the wrong scope")
		}
		finished := time.Now().UTC()
		j.Archive, j.LastSuccessAt, j.Result = name, &finished, "verified"
		record, err := recordScheduledFull(dest, name, prefix, runner)
		if err != nil {
			j.RetentionWarning = s.Policy.FullKeep > 0
			return fmt.Errorf("could not record verified full archive for retention: %w", err)
		}
		j.FullArchives = append(j.FullArchives, record)
		newArchive = &record
		return nil
	}()
	if resultErr != nil && j.Result != "verified" {
		j.Result = "failed"
	}
	if err := s.save(j); err != nil || resultErr != nil {
		return true, errors.Join(resultErr, err)
	}
	if newArchive == nil || s.Policy.FullKeep <= 0 {
		return true, nil
	}
	retentionErr := pruneScheduledFull(ctx, &j, *newArchive, s.Policy.FullKeep)
	j.RetentionWarning = retentionErr != nil
	return true, errors.Join(retentionErr, s.save(j))
}
