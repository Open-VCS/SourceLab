package main

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Open-VCS/SourceLab/internal/packageblob"
)

// Verify database ownership of the configured namespace without making core
// forge startup more brittle during an object storage service interruption.
// Actual object reads and writes verify TLS, authorization and checksums.
func openRemoteCIArtifactStore(ctx context.Context, db *sql.DB, cfg packageblob.S3Config) (*packageblob.S3Store, error) {
	remote, err := packageblob.NewS3(cfg)
	if err != nil {
		return nil, errors.New("invalid CI artifact object storage settings")
	}
	var scope string
	if remote != nil {
		scope = remote.Scope()
	}
	var invalid int
	err = db.QueryRowContext(ctx, "SELECT 1 FROM ci_artifact_objects WHERE scope<>? UNION ALL SELECT 1 FROM ci_job_outputs WHERE object_id<>'' AND storage_scope<>? LIMIT 1", scope, scope).Scan(&invalid)
	if err == nil {
		return nil, errors.New("CI artifact receipts still require their configured bucket and private prefix")
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, errors.New("could not check CI artifact storage ownership")
	}
	return remote, nil
}
