package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	appconfig "github.com/Open-VCS/SourceLab/config"
	"github.com/Open-VCS/SourceLab/internal/backup"
	"github.com/Open-VCS/SourceLab/internal/store"
)

var errAWSLoreFullBackup = errors.New("full SourceLab archives do not include AWS Lore storage; back up or restore the S3 bucket and DynamoDB tables separately with the SourceLab database")

func usesAWSLoreStorage(cfg config) bool {
	return cfg.configuration != nil && cfg.configuration.Value("lore_storage.backend") == "aws"
}

const defaultLoreDataRoot = ".data/lore"

const backupUsage = `Usage:
  sourcelab backup <archive.tar.gz|archive.tar.xz> [--compression-level fast|balanced|maximum] [--overwrite] [--dry-run]
  sourcelab restore <archive.tar.gz|archive.tar.xz> --confirm [--overwrite] [--dry-run] [--database-only]
  sourcelab restore --restic-extracted [--confirm|--dry-run] <private-extraction-dir> <manifest-relative-path>
  sourcelab verify <archive.tar.gz|archive.tar.xz>

The archive suffix selects the format. Balanced is the default preset.
Verification and restore identify compression by content, not the filename.

Backups include the SourceLab database snapshot and the configured repository
and Lore data roots, plus filesystem package payloads when configured. Stop SourceLab before taking a backup for a fully
quiescent repository snapshot. Archives never contain the Lore signing key,
database credentials, or other environment secrets.`

// parseCommandFlags accepts boolean long flags in any position so both
// `backup --dry-run PATH` and `backup PATH --dry-run` work.
func parseCommandFlags(args []string, known map[string]*bool) (positional []string, help bool, err error) {
	for _, arg := range args {
		switch {
		case arg == "-h" || arg == "--help":
			help = true
		case strings.HasPrefix(arg, "--"):
			name := strings.TrimPrefix(arg, "--")
			if name == "" {
				return nil, false, fmt.Errorf("%w: empty flag", errUsage)
			}
			if strings.ContainsRune(name, '=') {
				return nil, false, fmt.Errorf("%w: flag --%s does not take a value", errUsage, name)
			}
			target, ok := known[name]
			if !ok {
				return nil, false, fmt.Errorf("%w: unknown flag --%s", errUsage, name)
			}
			*target = true
		case strings.HasPrefix(arg, "-"):
			return nil, false, fmt.Errorf("%w: unknown flag %s", errUsage, arg)
		default:
			positional = append(positional, arg)
		}
	}
	return positional, help, nil
}

func backupRoots(cfg config) []backup.Root {
	repoRoot := cfg.repoRoot
	if repoRoot == "" {
		repoRoot = defaultRepoRoot
	}
	loreRoot := cfg.loreDataRoot
	if loreRoot == "" {
		loreRoot = defaultLoreDataRoot
	}
	return []backup.Root{
		{Kind: backup.RootKindRepositories, Path: repoRoot},
		{Kind: backup.RootKindLoreData, Path: loreRoot},
	}
}

// extractBackupCompressionLevel accepts both --compression-level=value and
// --compression-level value, preserving the existing interspersed flags.
func extractBackupCompressionLevel(args []string) ([]string, backup.CompressionLevel, error) {
	rest := make([]string, 0, len(args))
	var level backup.CompressionLevel
	for i := 0; i < len(args); i++ {
		arg := args[i]
		name, value, assigned := strings.Cut(arg, "=")
		if name != "--compression-level" {
			rest = append(rest, arg)
			continue
		}
		if level != "" {
			return nil, "", fmt.Errorf("%w: --compression-level is specified more than once", errUsage)
		}
		if !assigned && i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
			i++
			value = args[i]
		}
		switch backup.CompressionLevel(value) {
		case backup.CompressionFast, backup.CompressionBalanced, backup.CompressionMaximum:
			level = backup.CompressionLevel(value)
		default:
			return nil, "", fmt.Errorf("%w: --compression-level requires fast, balanced, or maximum", errUsage)
		}
	}
	return rest, level, nil
}

func cmdBackup(ctx context.Context, cfg config, args []string, stdout, stderr io.Writer) error {
	var overwrite, dryRun bool
	args, level, err := extractBackupCompressionLevel(args)
	if err != nil {
		return err
	}
	positional, help, err := parseCommandFlags(args, map[string]*bool{
		"overwrite": &overwrite,
		"dry-run":   &dryRun,
	})
	if err != nil {
		return err
	}
	if help {
		fmt.Fprintln(stdout, backupUsage)
		return nil
	}
	if len(positional) != 1 {
		return fmt.Errorf("%w: backup requires exactly one archive path", errUsage)
	}
	if usesAWSLoreStorage(cfg) {
		return errAWSLoreFullBackup
	}
	manifest, err := backup.Create(ctx, backup.CreateOptions{
		CompressionLevel: level,
		DatabaseURL:      cfg.databaseURL,
		Roots:            backupRoots(cfg),
		PackageRoot:      cfg.packageRoot,
		PackageS3:        cfg.packageS3,
		OutputPath:       positional[0],
		SourceLabVersion: version,
		LoreVersion:      appconfig.LoreVersion(),
		Overwrite:        overwrite,
		DryRun:           dryRun,
	})
	if err != nil {
		return store.RedactDatabaseError(cfg.databaseURL, err)
	}
	if dryRun {
		fmt.Fprintf(stdout, "backup plan for %s\n", positional[0])
		printBackupPlan(stdout, manifest)
		fmt.Fprintln(stdout, "dry run: no archive written")
		return nil
	}
	fmt.Fprintf(stdout, "wrote %s\n", positional[0])
	printBackupPlan(stdout, manifest)
	fmt.Fprintf(stdout, "checksums recorded for %d entries\n", len(manifest.Entries))
	return nil
}

func cmdVerify(ctx context.Context, args []string, stdout io.Writer) error {
	positional, help, err := parseCommandFlags(args, map[string]*bool{})
	if err != nil {
		return err
	}
	if help {
		fmt.Fprintln(stdout, backupUsage)
		return nil
	}
	if len(positional) != 1 {
		return fmt.Errorf("%w: verify requires exactly one archive path", errUsage)
	}
	manifest, err := backup.Verify(ctx, positional[0])
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "verified %s\n", positional[0])
	printBackupPlan(stdout, manifest)
	fmt.Fprintf(stdout, "checksums match for %d entries\n", len(manifest.Entries))
	return nil
}

func cmdRestore(ctx context.Context, cfg config, args []string, stdout, stderr io.Writer) error {
	var confirm, overwrite, dryRun, databaseOnly, resticExtracted bool
	positional, help, err := parseCommandFlags(args, map[string]*bool{
		"confirm":          &confirm,
		"database-only":    &databaseOnly,
		"restic-extracted": &resticExtracted,
		"overwrite":        &overwrite,
		"dry-run":          &dryRun,
	})
	if err != nil {
		return err
	}
	if help {
		fmt.Fprintln(stdout, backupUsage)
		return nil
	}
	if usesAWSLoreStorage(cfg) && (resticExtracted || !databaseOnly) {
		return errAWSLoreFullBackup
	}
	if resticExtracted {
		if len(positional) != 2 {
			return fmt.Errorf("%w: restore --restic-extracted requires the private extraction directory and relative manifest path", errUsage)
		}
		if overwrite || databaseOnly || !confirm && !dryRun {
			return fmt.Errorf("%w: incremental restore requires clean targets and --confirm (or --dry-run)", errUsage)
		}
		if err := checkPackageStorageIsolation(cfg); err != nil {
			return err
		}
		manifest, err := backup.RestoreExtractedIncremental(ctx, backup.ExtractedIncrementalOptions{
			ExtractionRoot: positional[0], ManifestPath: positional[1],
			RestoreOptions: backup.RestoreOptions{DatabaseURL: cfg.databaseURL, Roots: backupRoots(cfg),
				PackageRoot: cfg.packageRoot, Confirm: confirm, DryRun: dryRun},
		})
		if err != nil {
			return store.RedactDatabaseError(cfg.databaseURL, err)
		}
		if dryRun {
			fmt.Fprintln(stdout, "dry run: extracted snapshot verified, nothing restored")
		} else {
			fmt.Fprintln(stdout, "restored the paired incremental snapshot")
		}
		fmt.Fprintf(stdout, "verified filesystem package objects: %d\n", len(manifest.PackageObjects))
		return nil
	}
	if len(positional) != 1 {
		return fmt.Errorf("%w: restore requires exactly one archive path", errUsage)
	}
	if !confirm && !dryRun {
		return fmt.Errorf("%w: restore is destructive; pass --confirm to proceed", errUsage)
	}
	manifest, err := backup.Restore(ctx, backup.RestoreOptions{
		ArchivePath:  positional[0],
		DatabaseOnly: databaseOnly,
		DatabaseURL:  cfg.databaseURL,
		Roots:        backupRoots(cfg),
		PackageRoot:  cfg.packageRoot,
		PackageS3:    cfg.packageS3,
		Confirm:      confirm,
		Overwrite:    overwrite,
		DryRun:       dryRun,
	})
	if err != nil {
		return store.RedactDatabaseError(cfg.databaseURL, err)
	}
	if dryRun {
		fmt.Fprintf(stdout, "restore plan for %s\n", positional[0])
		printBackupPlan(stdout, manifest)
		fmt.Fprintln(stdout, "dry run: archive verified, nothing restored")
		return nil
	}
	fmt.Fprintf(stdout, "restored %s\n", positional[0])
	printBackupPlan(stdout, manifest)
	for _, note := range manifest.Notes {
		fmt.Fprintf(stdout, "note: %s\n", note)
	}
	return nil
}

func printBackupPlan(w io.Writer, manifest *backup.Manifest) {
	if manifest.Scope != "" {
		fmt.Fprintf(w, "scope: %s\n", manifest.Scope)
	}
	fmt.Fprintf(w, "format_version: %d\n", manifest.FormatVersion)
	fmt.Fprintf(w, "created_at: %s\n", manifest.CreatedAt.UTC().Format("2006-01-02T15:04:05Z"))
	fmt.Fprintf(w, "sourcelab_version: %s\n", manifest.SourceLabVersion)
	fmt.Fprintf(w, "lore_version: %s\n", manifest.LoreVersion)
	fmt.Fprintf(w, "database: %s (%s)\n", manifest.Database.Backend, manifest.Database.Method)
	if len(manifest.PackageObjects) > 0 && manifest.Scope == backup.ScopeDatabase {
		fmt.Fprintln(w, "note: filesystem package objects are not included; restore a full archive")
	}
	for _, root := range manifest.Roots {
		if len(manifest.Entries) == 0 {
			fmt.Fprintf(w, "root: %s (not scanned in dry run)\n", root.Kind)
			continue
		}
		fmt.Fprintf(w, "root: %s (%d files, %d bytes)\n", root.Kind, root.Files, root.Bytes)
	}
}
