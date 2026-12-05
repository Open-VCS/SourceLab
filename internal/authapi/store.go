package authapi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

type userRecord struct {
	id           string
	username     string
	email        string
	passwordHash string
	createdAt    time.Time
}

type sessionRecord struct {
	id            string
	userID        string
	sessionToken  string
	csrfToken     string
	createdAt     time.Time
	expiresAt     time.Time
	lastRotatedAt time.Time
}

func (s *server) emailExists(ctx context.Context, email string) (bool, error) {
	return s.rowExists(ctx, `SELECT 1 FROM users WHERE email = ? LIMIT 1`, email)
}

func (s *server) usernameExists(ctx context.Context, username string) (bool, error) {
	return s.rowExists(ctx, `SELECT 1 FROM users WHERE username = ? LIMIT 1`, username)
}

func (s *server) rowExists(ctx context.Context, query string, args ...any) (bool, error) {
	var one int
	err := s.db.QueryRowContext(ctx, query, args...).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func (s *server) createUser(ctx context.Context, username, email, passwordHash string) (userRecord, error) {
	record := userRecord{
		id:           uuid.NewString(),
		username:     username,
		email:        email,
		passwordHash: passwordHash,
		createdAt:    time.Now().UTC(),
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO users (id, username, email, password_hash, created_at) VALUES (?, ?, ?, ?, ?)`,
		record.id, record.username, record.email, record.passwordHash, formatDBTime(record.createdAt),
	)
	if err != nil {
		if isUniqueViolation(err) {
			return userRecord{}, errUserAlreadyExists()
		}
		return userRecord{}, errInternal(err)
	}
	return record, nil
}

func (s *server) findUserByEmail(ctx context.Context, email string) (userRecord, error) {
	return s.findUser(ctx, `WHERE email = ?`, email)
}

func (s *server) findUserByID(ctx context.Context, id string) (userRecord, error) {
	return s.findUser(ctx, `WHERE id = ?`, id)
}

func (s *server) findUser(ctx context.Context, predicate string, arg any) (userRecord, error) {
	var (
		record    userRecord
		createdAt dbTime
	)
	err := s.db.QueryRowContext(ctx,
		`SELECT id, username, email, password_hash, created_at FROM users `+predicate+` LIMIT 1`,
		arg,
	).Scan(&record.id, &record.username, &record.email, &record.passwordHash, &createdAt)
	if errors.Is(err, sql.ErrNoRows) {
		return userRecord{}, errInvalidCredentials()
	}
	if err != nil {
		return userRecord{}, errInternal(err)
	}
	record.createdAt = createdAt.Time
	return record, nil
}

func (s *server) createSession(ctx context.Context, userID, session, csrf string, now time.Time) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO sessions (id, user_id, session_token, csrf_token, created_at, expires_at, last_rotated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		uuid.NewString(),
		userID,
		session,
		csrf,
		formatDBTime(now),
		formatDBTime(now.Add(sessionDuration)),
		formatDBTime(now),
	)
	if err != nil {
		return errInternal(err)
	}
	return nil
}

func (s *server) findSessionByToken(ctx context.Context, token string) (sessionRecord, error) {
	var (
		record        sessionRecord
		createdAt     dbTime
		expiresAt     dbTime
		lastRotatedAt dbTime
	)
	err := s.db.QueryRowContext(ctx,
		`SELECT id, user_id, session_token, csrf_token, created_at, expires_at, last_rotated_at
		 FROM sessions WHERE session_token = ? LIMIT 1`,
		token,
	).Scan(
		&record.id,
		&record.userID,
		&record.sessionToken,
		&record.csrfToken,
		&createdAt,
		&expiresAt,
		&lastRotatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return sessionRecord{}, errAuthenticationRequired()
	}
	if err != nil {
		return sessionRecord{}, errInternal(err)
	}
	record.createdAt = createdAt.Time
	record.expiresAt = expiresAt.Time
	record.lastRotatedAt = lastRotatedAt.Time
	return record, nil
}

func (s *server) updateSessionTokens(ctx context.Context, id, session, csrf string, now time.Time) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE sessions
		 SET session_token = ?, csrf_token = ?, expires_at = ?, last_rotated_at = ?
		 WHERE id = ?`,
		session,
		csrf,
		formatDBTime(now.Add(sessionDuration)),
		formatDBTime(now),
		id,
	)
	if err != nil {
		return errInternal(err)
	}
	return nil
}

func (s *server) deleteSession(ctx context.Context, id string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE id = ?`, id); err != nil {
		return errInternal(err)
	}
	return nil
}

func isUniqueViolation(err error) bool {
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "unique constraint") || strings.Contains(message, "unique violation")
}

func formatDBTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339Nano)
}

// dbTime scans timestamps written by SeaORM (RFC3339-ish text), SQLite,
// PostgreSQL, or modernc.org/sqlite into a time.Time. Zone-less values are
// interpreted as UTC, matching the existing UTC storage convention.
type dbTime struct {
	time.Time
}

func (d *dbTime) Scan(value any) error {
	switch v := value.(type) {
	case time.Time:
		d.Time = v.UTC()
		return nil
	case int64:
		d.Time = time.Unix(v, 0).UTC()
		return nil
	case string:
		return d.parse(v)
	case []byte:
		return d.parse(string(v))
	case nil:
		return fmt.Errorf("scan time: NULL timestamp")
	default:
		return fmt.Errorf("scan time: unsupported type %T", value)
	}
}

func (d *dbTime) parse(value string) error {
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05.999999999-07:00",
		"2006-01-02 15:04:05.999999999 -07:00",
		"2006-01-02 15:04:05.999999999 -0700 MST",
		"2006-01-02T15:04:05.999999999",
		"2006-01-02 15:04:05.999999999",
		"2006-01-02 15:04:05",
		"2006-01-02",
	}
	for _, layout := range layouts {
		parsed, err := time.Parse(layout, value)
		if err == nil {
			d.Time = parsed.UTC()
			return nil
		}
	}
	return fmt.Errorf("scan time: unrecognized timestamp %q", value)
}
