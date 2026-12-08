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
	ResticPasswordFile string
	DailyUTC           string
	StorageRoot        string
	Destination        string
}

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
}

// scheduleJournal is private state, not an admin response. Keeping it next to
// the configuration lets the serving and stopped-container runner agree on
// which slot was attempted, including after restarts.
type scheduleJournal struct {
	LastAttemptAt *time.Time
	LastSuccessAt *time.Time
	Archive       string
	Result        string
	Slot          string
}

type Schedule struct {
	Policy        Policy
	StateFile     string
	CreateOptions CreateOptions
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

func (s Schedule) slot(now time.Time) (time.Time, error) {
	at, err := time.Parse("15:04", s.Policy.DailyUTC)
	if err != nil || at.Format("15:04") != s.Policy.DailyUTC {
		return time.Time{}, errors.New("invalid scheduled backup time")
	}
	now = now.UTC()
	return time.Date(now.Year(), now.Month(), now.Day(), at.Hour(), at.Minute(), 0, 0, time.UTC), nil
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
	result.LastAttemptAt, result.LastSuccessAt, result.Archive = j.LastAttemptAt, j.LastSuccessAt, j.Archive
	if j.Result != "" {
		result.Result = j.Result
	}
	switch result.Result {
	case "running":
		result.Message = "Backup started; no verified completion has been recorded."
	case "failed":
		result.Message = "Backup did not finish and verify. Check the server or host runner logs."
	case "verified":
		result.Message = "The latest scheduled backup passed verification."
	}
	if s.Policy.Enabled {
		due, err := s.slot(now)
		if err != nil {
			return result, err
		}
		if j.Slot == due.Format(time.DateOnly) {
			due = due.AddDate(0, 0, 1)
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
// service. It does not write an archive or reserve the daily slot.
func (s Schedule) Preflight(ctx context.Context, runner Scope) error {
	dest, err := s.destination()
	if err != nil {
		return err
	}
	opts := s.CreateOptions
	opts.Scope, opts.OutputPath, opts.DryRun = runner, filepath.Join(dest, ".sourcelab-backup-preflight.tar.gz"), true
	if runner == ScopeDatabase {
		opts.Roots = nil
	}
	if _, err = Create(ctx, opts); err != nil {
		return err
	}
	if s.Policy.Mode == ModeIncremental {
		return s.incrementalPreflight(ctx, dest)
	}
	return nil
}

// Try claims at most one attempt per UTC day across restarts and cooperating
// processes. It succeeds only after re-reading and verifying the published
// archive. It never overwrites or rotates archives.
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
	if err := s.save(j); err != nil {
		return false, err
	}

	opts := s.CreateOptions
	opts.Scope = runner
	if runner == ScopeDatabase {
		opts.Roots = nil
	}
	resultErr := func() error {
		dest, err := s.destination()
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
		name := fmt.Sprintf("sourcelab-%s-%s.tar.gz", runner, now.Format("20060102T150405Z"))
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
		return nil
	}()
	if resultErr != nil {
		j.Result = "failed"
	}
	return true, errors.Join(resultErr, s.save(j))
}
