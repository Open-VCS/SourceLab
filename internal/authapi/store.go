package authapi

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/Open-VCS/SourceLab/internal/websession"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type userRecord struct {
	id           string
	username     string
	email        string
	passwordHash string
	isAdmin      bool
	suspended    bool
	createdAt    time.Time
}

type sessionRecord struct {
	id                 string
	userID             string
	csrfDigest         string
	createdAt          time.Time
	expiresAt          time.Time
	lastRotatedAt      time.Time
	externalIdentityID string
}

func (s *server) emailExists(ctx context.Context, email string) (bool, error) {
	return s.rowExists(ctx, "LOWER(email) = ?", normalizedIdentity(email))
}

func (s *server) usernameExists(ctx context.Context, username string) (bool, error) {
	return s.rowExists(ctx, "LOWER(username) = ?", normalizedIdentity(username))
}

func (s *server) rowExists(ctx context.Context, predicate string, arg any) (bool, error) {
	err := s.orm.WithContext(ctx).Select("id").Where(predicate, arg).Take(&userRow{}).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func (s *server) createUser(ctx context.Context, username, email, passwordHash string) (userRecord, error) {
	return s.createUserAuthorized(ctx, username, email, passwordHash, nil)
}

func (s *server) createUserAuthorized(ctx context.Context, username, email, passwordHash string, authorize func(*gorm.DB, string) error) (userRecord, error) {
	record := userRecord{
		id:           uuid.NewString(),
		username:     username,
		email:        normalizedIdentity(email),
		passwordHash: passwordHash,
		createdAt:    time.Now().UTC(),
	}
	row := userRow{
		ID:           record.id,
		Username:     record.username,
		Email:        record.email,
		PasswordHash: record.passwordHash,
		CreatedAt:    formatDBTime(record.createdAt),
	}
	err := s.sessionStore(ctx).Transaction(func(tx *gorm.DB) error {
		if err := store.LockAccountIdentifiers(tx); err != nil {
			return err
		}
		if authorize != nil {
			if err := authorize(tx, row.Email); err != nil {
				return err
			}
		}
		if err := store.CheckAccountIdentifierWrite(tx, "", row.Email, row.Username); err != nil {
			return err
		}
		return tx.Create(&row).Error
	})
	if err != nil {
		var precondition *Error
		if errors.As(err, &precondition) {
			return userRecord{}, precondition
		}
		if errors.Is(err, store.ErrAccountIdentifierTaken) || isUniqueViolation(err) {
			return userRecord{}, errUserAlreadyExists()
		}
		return userRecord{}, errInternal(err)
	}
	return record, nil
}

func (s *server) findUserByLogin(ctx context.Context, identifier string) (userRecord, error) {
	// Password managers replay whichever identifier the registration form used
	// (often the username) and mobile keyboards can change the case or add
	// surrounding whitespace. Resolve either identifier case-insensitively so
	// those variants do not surface as "invalid credentials" for a correct
	// password.
	normalized := normalizedIdentity(identifier)
	return s.findUser(ctx,
		"LOWER(email) = ? OR LOWER(username) = ?",
		normalized, normalized)
}

// normalizedIdentity is the comparison form used for username and email
// lookups.
func normalizedIdentity(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}

func (s *server) findUserByID(ctx context.Context, id string) (userRecord, error) {
	return s.findUser(ctx, "id = ?", id)
}

func (s *server) findUser(ctx context.Context, predicate string, args ...any) (userRecord, error) {
	var row userRow
	err := s.orm.WithContext(ctx).Where(predicate, args...).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return userRecord{}, errInvalidCredentials()
	}
	if err != nil {
		return userRecord{}, errInternal(err)
	}
	createdAt, err := parseStoredTime(row.CreatedAt)
	if err != nil {
		return userRecord{}, errInternal(err)
	}
	return userRecord{
		id:           row.ID,
		username:     row.Username,
		email:        row.Email,
		passwordHash: row.PasswordHash,
		isAdmin:      row.IsAdmin,
		suspended:    row.Suspended,
		createdAt:    createdAt,
	}, nil
}

// Session SQL may carry credential digests or private IDs. Do not include
// these values or backing-driver errors in request or SQL diagnostics.
func (s *server) sessionStore(ctx context.Context) *gorm.DB {
	return s.orm.WithContext(ctx).Session(&gorm.Session{Logger: logger.Discard})
}

func errSessionStore() *Error {
	return newError(http.StatusInternalServerError, "could not access the web session")
}

func (s *server) createSession(ctx context.Context, userID, session, csrf string, now time.Time) error {
	return s.createSessionUntil(ctx, userID, session, csrf, "", now, now.Add(sessionDuration))
}

func (s *server) createSessionUntil(ctx context.Context, userID, session, csrf, identityID string, now, expiry time.Time) error {
	row := sessionRow{
		ID:                 uuid.NewString(),
		UserID:             userID,
		SessionDigest:      websession.IDDigest(session),
		CSRFDigest:         websession.CSRFDigest(csrf),
		CreatedAt:          formatDBTime(now),
		ExpiresAt:          formatDBTime(expiry),
		ExternalIdentityID: identityID,
		LastRotatedAt:      formatDBTime(now),
	}
	if err := s.sessionStore(ctx).Create(&row).Error; err != nil {
		return errSessionStore()
	}
	return nil
}

func (s *server) findSessionByToken(ctx context.Context, token string) (sessionRecord, error) {
	if !websession.ValidRaw(token) {
		return sessionRecord{}, errAuthenticationRequired()
	}
	digest := websession.IDDigest(token)
	var row sessionRow
	err := s.sessionStore(ctx).Where("session_token = ?", digest).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return sessionRecord{}, errAuthenticationRequired()
	}
	if err != nil {
		return sessionRecord{}, errSessionStore()
	}
	// Some databases use case-insensitive text collations. Even if their
	// lookup admits a damaged noncanonical digest, the app does not.
	if subtle.ConstantTimeCompare([]byte(row.SessionDigest), []byte(digest)) != 1 || !websession.ValidDigest(row.CSRFDigest) {
		return sessionRecord{}, errAuthenticationRequired()
	}
	createdAt, err := parseStoredTime(row.CreatedAt)
	if err != nil {
		return sessionRecord{}, errSessionStore()
	}
	expiresAt, err := parseStoredTime(row.ExpiresAt)
	if err != nil {
		return sessionRecord{}, errSessionStore()
	}
	lastRotatedAt, err := parseStoredTime(row.LastRotatedAt)
	if err != nil {
		return sessionRecord{}, errSessionStore()
	}
	return sessionRecord{
		id:                 row.ID,
		userID:             row.UserID,
		csrfDigest:         row.CSRFDigest,
		createdAt:          createdAt,
		expiresAt:          expiresAt,
		lastRotatedAt:      lastRotatedAt,
		externalIdentityID: row.ExternalIdentityID,
	}, nil
}

func (s *server) updateSessionTokens(ctx context.Context, id, session, csrf string, now time.Time) error {
	err := s.sessionStore(ctx).Model(&sessionRow{}).Where("id = ?", id).Updates(map[string]any{
		"session_token":   websession.IDDigest(session),
		"csrf_token":      websession.CSRFDigest(csrf),
		"expires_at":      formatDBTime(now.Add(sessionDuration)),
		"last_rotated_at": formatDBTime(now),
	}).Error
	if err != nil {
		return errSessionStore()
	}
	return nil
}

func (s *server) deleteSession(ctx context.Context, id string) error {
	if err := s.sessionStore(ctx).Where("id = ?", id).Delete(&sessionRow{}).Error; err != nil {
		return errSessionStore()
	}
	return nil
}

// deleteSessionsForUser invalidates every stored session for a user. It is
// used when an account is suspended and when a suspended session is detected.
func (s *server) deleteSessionsForUser(ctx context.Context, userID string) error {
	if err := s.sessionStore(ctx).Where("user_id = ?", userID).Delete(&sessionRow{}).Error; err != nil {
		return errSessionStore()
	}
	return nil
}

func isUniqueViolation(err error) bool {
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "unique constraint") ||
		strings.Contains(message, "unique violation") ||
		strings.Contains(message, "duplicate entry") ||
		strings.Contains(message, "duplicate key")
}

func formatDBTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339Nano)
}

// dbTime scans RFC3339-ish text timestamps returned by any supported driver
// into a time.Time. Zone-less values are interpreted as UTC, matching the
// existing UTC storage convention.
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
