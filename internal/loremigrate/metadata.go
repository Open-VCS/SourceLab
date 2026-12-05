package loremigrate

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// ExpectedRepository is one row from the application's repositories table.
type ExpectedRepository struct {
	ID                string
	StorageID         string
	LoreRepositoryID  string
	RemoteName        string
	ProvisioningState string
}

// Metadata is the read-only application state that must agree with the
// physical Lore data. ReadMetadata never writes to the database.
type Metadata struct {
	Ledger          []string
	AppMetadataKeys []string
	SchemaVersions  []string
	Repositories    []ExpectedRepository
}

// ReadMetadata reads the SeaORM ledger, application metadata and repository
// rows through the caller's existing database handle. It performs only SELECT
// statements and works on every dialect store.Open supports.
func ReadMetadata(ctx context.Context, db *sql.DB) (Metadata, error) {
	if db == nil {
		return Metadata{}, fmt.Errorf("loremigrate: database handle is nil")
	}

	var metadata Metadata

	ledger, err := queryColumn(ctx, db,
		`SELECT * FROM seaql_migrations ORDER BY applied_at, version`, "version")
	if err != nil {
		return Metadata{}, fmt.Errorf("loremigrate: read seaql_migrations ledger: %w", err)
	}
	metadata.Ledger = ledger

	keys, err := queryColumn(ctx, db, `SELECT * FROM app_metadata ORDER BY 1`, "key")
	if err != nil {
		return Metadata{}, fmt.Errorf("loremigrate: read app_metadata keys: %w", err)
	}
	metadata.AppMetadataKeys = keys

	versions, err := queryColumn(ctx, db,
		`SELECT * FROM app_schema_version ORDER BY 1`, "version")
	if err != nil {
		return Metadata{}, fmt.Errorf("loremigrate: read app_schema_version: %w", err)
	}
	metadata.SchemaVersions = versions

	rows, err := queryMappedRows(ctx, db,
		`SELECT * FROM repositories ORDER BY storage_id, id`)
	if err != nil {
		return Metadata{}, fmt.Errorf("loremigrate: read repositories: %w", err)
	}
	for _, row := range rows {
		metadata.Repositories = append(metadata.Repositories, ExpectedRepository{
			ID:                row["id"],
			StorageID:         row["storage_id"],
			LoreRepositoryID:  row["lore_repository_id"],
			RemoteName:        row["lore_remote_name"],
			ProvisioningState: row["provisioning_state"],
		})
	}

	return metadata, nil
}

// Severity classifies a compatibility finding.
type Severity string

const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
)

// Issue is one compatibility finding from Check.
type Issue struct {
	Severity Severity
	Code     string
	Message  string
}

// Report is the result of comparing physical repositories with application
// metadata.
type Report struct {
	Layout          Layout
	RepositoryCount int
	ExpectedCount   int
	Issues          []Issue
	Supported       bool
}

// Check compares an inspected data root with application metadata. A report is
// Supported only when the layout is flat or nested, every expected repository
// is present and standalone, and every recorded Lore id matches the physical
// .lore/id. Warnings describe orphaned physical repositories but do not block.
func Check(inventory Inventory, metadata Metadata) Report {
	report := Report{
		Layout:          inventory.Layout,
		RepositoryCount: len(inventory.Repositories),
		ExpectedCount:   len(metadata.Repositories),
	}

	for _, warning := range inventory.Warnings {
		report.issues(SeverityWarning, "inventory", warning)
	}

	switch inventory.Layout {
	case LayoutFlat, LayoutNested:
	case LayoutEmpty:
		report.issues(SeverityError, "layout-empty", "data root holds no Lore repositories")
	case LayoutMixed:
		report.issues(SeverityError, "layout-mixed",
			"data root holds both flat and nested repository layouts; choose one root")
	default:
		report.issues(SeverityError, "layout-unknown",
			fmt.Sprintf("unsupported legacy layout %q", inventory.Layout))
	}

	physical := make(map[string]Repository, len(inventory.Repositories))
	loreIDs := make(map[string]string, len(inventory.Repositories))
	for _, repository := range inventory.Repositories {
		key := strings.ToLower(repository.StorageID)
		if existing, ok := physical[key]; ok {
			report.issues(SeverityError, "duplicate-storage-id",
				fmt.Sprintf("storage id %s appears at both %s and %s",
					repository.StorageID, existing.RelativePath, repository.RelativePath))
			continue
		}
		physical[key] = repository

		if !validStorageID(repository.StorageID) {
			report.issues(SeverityError, "malformed-storage-id",
				fmt.Sprintf("%s is not a dashed UUID", repository.RelativePath))
		}
	}

	expected := make(map[string]struct{}, len(metadata.Repositories))
	for _, repository := range metadata.Repositories {
		key := strings.ToLower(strings.TrimSpace(repository.StorageID))
		if key == "" {
			report.issues(SeverityError, "metadata-storage-id-empty",
				fmt.Sprintf("repository %s has an empty storage_id", repository.ID))
			continue
		}
		if _, ok := expected[key]; ok {
			report.issues(SeverityError, "metadata-storage-id-duplicate",
				fmt.Sprintf("storage id %s appears more than once in repositories", repository.StorageID))
			continue
		}
		expected[key] = struct{}{}

		physicalRepository, ok := physical[key]
		if !ok {
			report.issues(SeverityError, "metadata-repository-missing",
				fmt.Sprintf("repository %s (storage %s) has no repository directory",
					repository.ID, repository.StorageID))
			continue
		}
		checkRepository(&report, physicalRepository, loreIDs)

		recorded := NormalizeRepositoryID(repository.LoreRepositoryID)
		switch {
		case recorded == "" && repository.ProvisioningState == "active":
			report.issues(SeverityError, "metadata-repository-id-missing",
				fmt.Sprintf("active repository %s has no lore_repository_id", repository.ID))
		case recorded != "" && !validRepositoryID(recorded):
			report.issues(SeverityError, "metadata-repository-id-malformed",
				fmt.Sprintf("repository %s has malformed lore_repository_id %q",
					repository.ID, repository.LoreRepositoryID))
		case recorded != "" && physicalRepository.RepositoryID != "" &&
			recorded != NormalizeRepositoryID(physicalRepository.RepositoryID):
			report.issues(SeverityError, "metadata-repository-id-mismatch",
				fmt.Sprintf("repository %s records Lore id %s but %s contains %s",
					repository.ID, recorded, physicalRepository.RelativePath, physicalRepository.RepositoryID))
		}
	}

	if len(metadata.Repositories) == 0 {
		for _, repository := range physical {
			checkRepository(&report, repository, loreIDs)
		}
	}

	for key, repository := range physical {
		if _, ok := expected[key]; !ok {
			report.issues(SeverityWarning, "inventory-repository-orphan",
				fmt.Sprintf("%s is not referenced by any repositories row", repository.RelativePath))
		}
	}

	if len(metadata.Repositories) == 0 && inventory.Layout != LayoutEmpty {
		report.issues(SeverityWarning, "metadata-empty",
			"no application repository rows were supplied; physical repositories were not cross-checked")
	}
	if len(metadata.Ledger) == 0 {
		report.issues(SeverityError, "metadata-ledger-empty",
			"the SeaORM seaql_migrations ledger is empty or missing")
	}

	report.Supported = !hasErrors(report.Issues)
	return report
}

func checkRepository(report *Report, repository Repository, loreIDs map[string]string) {
	if !validRepositoryID(repository.RepositoryID) {
		report.issues(SeverityError, "missing-repository-id",
			fmt.Sprintf("%s has no valid .lore/id", repository.RelativePath))
	} else if previous, ok := loreIDs[repository.RepositoryID]; ok {
		report.issues(SeverityError, "duplicate-repository-id",
			fmt.Sprintf("%s and %s both contain Lore id %s",
				previous, repository.RelativePath, repository.RepositoryID))
	} else {
		loreIDs[repository.RepositoryID] = repository.RelativePath
	}
	if !repository.Standalone {
		report.issues(SeverityError, "repository-not-standalone",
			fmt.Sprintf("%s has no local immutable/mutable store; its content may live in shared stores",
				repository.RelativePath))
	}
}

func (r *Report) issues(severity Severity, code, message string) {
	r.Issues = append(r.Issues, Issue{Severity: severity, Code: code, Message: message})
}

func hasErrors(issues []Issue) bool {
	for _, issue := range issues {
		if issue.Severity == SeverityError {
			return true
		}
	}
	return false
}

func queryColumn(ctx context.Context, db *sql.DB, query, column string) ([]string, error) {
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	columns, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	index := -1
	for i, name := range columns {
		if name == column {
			index = i
			break
		}
	}
	if index < 0 {
		return nil, fmt.Errorf("column %q not found in %q", column, query)
	}

	var values []string
	for rows.Next() {
		row, err := scanRow(rows, len(columns))
		if err != nil {
			return nil, err
		}
		values = append(values, columnString(row[index]))
	}
	return values, rows.Err()
}

func queryMappedRows(ctx context.Context, db *sql.DB, query string) ([]map[string]string, error) {
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	columns, err := rows.Columns()
	if err != nil {
		return nil, err
	}

	var result []map[string]string
	for rows.Next() {
		values, err := scanRow(rows, len(columns))
		if err != nil {
			return nil, err
		}
		row := make(map[string]string, len(columns))
		for i, name := range columns {
			row[name] = columnString(values[i])
		}
		result = append(result, row)
	}
	return result, rows.Err()
}

func scanRow(rows *sql.Rows, count int) ([]any, error) {
	values := make([]any, count)
	pointers := make([]any, count)
	for i := range values {
		pointers[i] = &values[i]
	}
	if err := rows.Scan(pointers...); err != nil {
		return nil, err
	}
	return values, nil
}

func columnString(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case []byte:
		return string(typed)
	default:
		return fmt.Sprint(typed)
	}
}
