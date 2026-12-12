package store

import (
	"context"
	"database/sql"
	"errors"
	"log"

	"github.com/Open-VCS/VersionLab/internal/websession"
)

// migrateSessionDigests replaces legacy bearer and CSRF tokens in-place in one
// transaction. Use database/sql and return static errors to avoid sending old
// credentials (including unique-index errors) to the GORM logger or operator.
func migrateSessionDigests(ctx context.Context, db *sql.DB, dialect Dialect) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return errors.New("store: begin web session credential migration")
	}
	defer func() { _ = tx.Rollback() }()
	const candidates = `SELECT id, session_token, csrf_token FROM sessions
		WHERE (session_token NOT LIKE ? OR csrf_token NOT LIKE ?)`
	order := " ORDER BY id LIMIT 128"
	if dialect == DialectPostgres || dialect == DialectMySQL {
		order += " FOR UPDATE"
	}
	type legacySession struct{ id, session, csrf string }
	revoked := 0
	pattern := websession.Prefix + "%"
	var after string
	for {
		query, args := candidates, []any{pattern, pattern}
		if after != "" {
			query += " AND id > ?"
			args = append(args, after)
		}
		rows, err := tx.QueryContext(ctx, query+order, args...)
		if err != nil {
			return errors.New("store: read legacy web sessions for migration")
		}
		batch := make([]legacySession, 0, 128)
		for rows.Next() {
			var row legacySession
			if err := rows.Scan(&row.id, &row.session, &row.csrf); err != nil {
				_ = rows.Close()
				return errors.New("store: invalid legacy web session row")
			}
			batch = append(batch, row)
		}
		_ = rows.Close()
		if rows.Err() != nil {
			return errors.New("store: read legacy web sessions for migration")
		}
		if len(batch) == 0 {
			break
		}
		// The deployer stops all old servers before this migration. On network
		// databases the selected rows are additionally locked until commit.
		for _, row := range batch {
			after = row.id
			switch {
			case websession.ValidDigest(row.session) && websession.ValidDigest(row.csrf):
				// Should never be selected; do not spin if a future change widens the selection.
				return errors.New("store: incompatible web session digest migration state")
			case !websession.ValidRaw(row.session) || !websession.ValidRaw(row.csrf):
				// An incomplete/malformed legacy credential is not a valid session.
				// Do not expose which session this affected.
				if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE id = ?`, row.id); err != nil {
					return errors.New("store: revoke invalid legacy web session")
				}
				revoked++
			default:
				if _, err := tx.ExecContext(ctx, `UPDATE sessions SET session_token = ?, csrf_token = ? WHERE id = ?`,
					websession.IDDigest(row.session), websession.CSRFDigest(row.csrf), row.id); err != nil {
					return errors.New("store: save web session credential digests")
				}
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return errors.New("store: commit web session credential migration")
	}
	if revoked > 0 {
		log.Printf("versionlab: revoked %d invalid legacy web session records during upgrade", revoked)
	}
	return nil
}
