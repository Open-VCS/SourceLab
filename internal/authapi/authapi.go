// Package authapi ports SourceLab's cookie-session authentication endpoints and
// the shared request-principal seam to the Go backend.
//
// It preserves the existing HTTP contract:
//
//	POST /api/v1/auth/register
//	POST /api/v1/auth/login
//	GET  /api/v1/auth/me
//	POST /api/v1/auth/logout
//	GET  /api/v1/auth/lore-tokens
//	POST /api/v1/auth/lore-tokens
//	DELETE /api/v1/auth/lore-tokens/{id}
//
// Sessions are stored in the existing users/sessions tables, password hashes
// remain Argon2id PHC strings, and the session/CSRF cookies keep their existing
// names and security attributes. Other handlers can resolve the authenticated
// user with UserID. Managed Lore token metadata lives in lore_tokens and raw
// JWTs are returned only once; LoreTokenVerifier is the revocation-aware seam
// for transport code that needs to validate them.
package authapi

import (
	"context"
	"crypto/cipher"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/clientip"
	"github.com/Open-VCS/SourceLab/internal/instance"
	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/mfa"
	"github.com/Open-VCS/SourceLab/internal/store"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type server struct {
	db              *sql.DB
	orm             *gorm.DB
	cfg             config
	instanceManager *instanceconfig.Manager
	loginGuard      *loginLimits
	loginProxies    map[netip.Addr]struct{}
	totpCipher      cipher.AEAD
	totpClock       func() time.Time
	oidcHTTP        *http.Client
}

type registerRequest struct {
	Username   string `json:"username"`
	Email      string `json:"email"`
	Password   string `json:"password"`
	InviteCode string `json:"invite_code,omitempty"`
}

type loginRequest struct {
	MFACode  string `json:"mfa_code"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

type userResponse struct {
	Appearance *appearance `json:"appearance,omitempty"`
	ID         string      `json:"id"`
	Username   string      `json:"username"`
	Email      string      `json:"email"`
	IsAdmin    bool        `json:"is_admin"`
	CreatedAt  string      `json:"created_at"`
}

type authResponse struct {
	User userResponse `json:"user"`
}

func userResponseFrom(record userRecord) userResponse {
	return userResponse{
		Appearance: parseAppearance(record.appearance),
		ID:         record.id,
		Username:   record.username,
		Email:      record.email,
		IsAdmin:    record.isAdmin,
		CreatedAt:  record.createdAt.UTC().Format(time.RFC3339Nano),
	}
}

// Register installs the authentication routes on mux. The serving process
// supplies its validated instance configuration.
func Register(mux *http.ServeMux, db *sql.DB, managers ...*instanceconfig.Manager) AdminDestructiveProof {
	s := newServer(db, activeConfig(managers...))
	if len(managers) > 0 {
		s.instanceManager = managers[0]
	}
	if s.instanceManager != nil {
		s.totpCipher, _ = mfa.Key(s.instanceManager.Value("security.totp_encryption_key").(string))
		s.loginProxies, _ = clientip.TrustedProxies(s.instanceManager.Value("authentication.login_trusted_proxies").([]string))
	}
	s.routes(mux)
	return s.destructiveAdminProof
}

// LoreTokenIssuer mints the JWT handed to a native Lore client. cmd wires the
// asymmetric issuer after startup so stock Lore can verify the token against
// the published JWKS; without it tokens fall back to the legacy HS256 format.
type LoreTokenIssuer func(userID, username, jti, scopes string, expiresAt time.Time) (string, error)

var loreTokenIssuer LoreTokenIssuer

// SetLoreTokenIssuer installs the process-wide Lore token signer. It must be
// called before serving requests.
func SetLoreTokenIssuer(issuer LoreTokenIssuer) { loreTokenIssuer = issuer }

func newServer(db *sql.DB, cfg config) *server {
	return &server{db: db, orm: mustGormDB(db), cfg: cfg}
}

func (s *server) routes(mux *http.ServeMux) {
	s.loginGuard = newLoginLimits()
	mux.HandleFunc("POST /api/v1/auth/register", s.register)
	mux.HandleFunc("POST /api/v1/auth/login", s.login)
	mux.HandleFunc("GET /api/v1/auth/me", s.me)
	mux.HandleFunc("PUT /api/v1/user/appearance", s.saveAppearance)
	s.registerTOTP(mux)
	s.registerPasskeys(mux)
	s.registerAccountCredentials(mux)
	s.registerEmailVerification(mux)
	s.registerAdminCredentials(mux)
	s.registerOIDC(mux)
	s.registerWebPolicy(mux)
	mux.HandleFunc("POST /api/v1/auth/logout", s.logout)
	mux.HandleFunc("GET /api/v1/auth/lore-tokens", s.listLoreTokens)
	mux.HandleFunc("POST /api/v1/auth/lore-tokens", s.createLoreToken)
	mux.HandleFunc("DELETE /api/v1/auth/lore-tokens/{id}", s.revokeLoreToken)
}

// UserID resolves the authenticated user's ID from the session cookie. For
// unsafe methods it also enforces the session CSRF token and Origin, matching
// the previous authorize_request seam. Callers should map failures with
// WriteError.
func UserID(r *http.Request, db *sql.DB, managers ...*instanceconfig.Manager) (string, error) {
	return newServer(db, activeConfig(managers...)).userID(r)
}

// SessionUserID reports whether the request carries a valid, unexpired session
// for an active account. It is the identity-only seam for instance-wide
// browsing gates: unlike UserID it deliberately skips unsafe-method CSRF and
// Origin enforcement, which remains the responsibility of the endpoint that
// performs the write. Any storage failure is treated as unauthenticated.
func SessionUserID(r *http.Request, db *sql.DB, managers ...*instanceconfig.Manager) (string, bool) {
	session, err := newServer(db, activeConfig(managers...)).authenticatedSession(r)
	if err != nil {
		return "", false
	}
	return session.userID, true
}

func (s *server) userID(r *http.Request) (string, error) {
	session, err := s.authenticatedSession(r)
	if err != nil {
		return "", err
	}
	if requiresCSRF(r.Method) {
		if err := validateCSRF(r, session.csrfDigest); err != nil {
			return "", err
		}
		if err := validateOrigin(r, s.cfg.allowedOrigins); err != nil {
			return "", err
		}
	}
	return session.userID, nil
}

// authenticatedSession reads the session cookie, loads the session, rejects
// expired sessions, and returns it.
func (s *server) authenticatedSession(r *http.Request) (sessionRecord, error) {
	token, ok := sessionToken(r)
	if !ok {
		return sessionRecord{}, errAuthenticationRequired()
	}
	session, err := s.findSessionByToken(r.Context(), token)
	if err != nil {
		return sessionRecord{}, err
	}
	if !time.Now().UTC().Before(session.expiresAt) {
		_ = s.deleteSession(r.Context(), session.id)
		return sessionRecord{}, errAuthenticationRequired()
	}
	// Suspended accounts must not keep using an already-issued session. The
	// account row is the authority, so this also covers suspensions applied
	// outside the admin API. Delete every session for the user and refuse the
	// request.
	var account userRow
	err = s.orm.WithContext(r.Context()).
		Select("id, suspended").
		Where("id = ?", session.userID).
		Take(&account).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		_ = s.deleteSession(r.Context(), session.id)
		return sessionRecord{}, errAuthenticationRequired()
	}
	if err != nil {
		return sessionRecord{}, errInternal(err)
	}
	if account.Suspended {
		_ = s.deleteSessionsForUser(r.Context(), session.userID)
		return sessionRecord{}, errAccountSuspended()
	}
	if session.externalIdentityID != "" && !s.oidcSessionAllowed(r.Context(), session) {
		_ = s.deleteSession(r.Context(), session.id)
		return sessionRecord{}, errAuthenticationRequired()
	}
	return session, nil
}

func (s *server) register(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if err := validateOrigin(r, s.cfg.allowedOrigins); err != nil {
		WriteError(w, err)
		return
	}

	var req registerRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	if err := decoder.Decode(&req); err != nil || !errors.Is(decoder.Decode(new(json.RawMessage)), io.EOF) {
		WriteError(w, newError(http.StatusBadRequest, "invalid request body"))
		return
	}
	if req.Username == "" || req.Email == "" || req.Password == "" {
		WriteError(w, errInvalidCredentials())
		return
	}

	ctx := r.Context()
	settings, err := instance.Policy(ctx, s.orm, s.instanceManager)
	if err != nil {
		WriteError(w, errInternal(err))
		return
	}
	invited := strings.TrimSpace(req.InviteCode) != ""
	if authErr := checkRegistrationPolicy(settings, invited); authErr != nil {
		WriteError(w, authErr)
		return
	}
	if !s.instanceManager.AllowsRegistrationEmail(req.Email) {
		WriteError(w, errRegistrationEmailNotAllowed())
		return
	}
	if invited {
		if err := store.CheckRegistrationInvite(s.sessionStore(ctx), req.InviteCode, normalizedIdentity(req.Email), time.Now()); err != nil {
			WriteError(w, registrationInviteError(err))
			return
		}
	}

	length, policyErr := ValidateNewPassword(req.Password, s.instanceManager.MinimumPasswordLength())
	if policyErr != nil {
		WriteError(w, errInvalidOperation(policyErr.Error()))
		return
	}

	exists, err := s.emailExists(ctx, req.Email)
	if err != nil {
		WriteError(w, err)
		return
	}
	if exists {
		WriteError(w, errUserAlreadyExists())
		return
	}
	exists, err = s.usernameExists(ctx, req.Username)
	if err != nil {
		WriteError(w, err)
		return
	}
	if exists {
		WriteError(w, errUserAlreadyExists())
		return
	}

	hash, err := hashPassword(req.Password)
	if err != nil {
		WriteError(w, errInternal(err))
		return
	}
	user, err := s.createUserAuthorized(ctx, req.Username, req.Email, hash, func(tx *gorm.DB, email string) error {
		current, err := instance.Policy(ctx, tx, s.instanceManager)
		if err != nil {
			return errInternal(err)
		}
		if authErr := checkRegistrationPolicy(current, invited); authErr != nil {
			return authErr
		}
		if err := ValidatePasswordLength(length, s.instanceManager.MinimumPasswordLength()); err != nil {
			return errInvalidOperation(err.Error())
		}

		if !s.instanceManager.AllowsRegistrationEmail(email) {
			return errRegistrationEmailNotAllowed()
		}
		if invited {
			if err := store.ConsumeRegistrationInvite(tx, req.InviteCode, email, time.Now()); err != nil {
				return registrationInviteError(err)
			}
		}
		return nil
	})
	if err != nil {
		WriteError(w, err)
		return
	}
	// The first account on a fresh instance becomes the administrator. The
	// marker in app_metadata makes this decision atomic across concurrent
	// registrations. A bootstrap failure must not discard the created account;
	// startup and later registrations retry the idempotent seed.
	promoted, err := instance.EnsureBootstrapAdminORM(ctx, s.orm)
	if err != nil {
		log.Printf("sourcelab: bootstrap administrator: %v", err)
	} else if promoted {
		// The response is built from the pre-bootstrap record. Reload it so
		// is_admin reflects the account that actually holds the promotion.
		if refreshed, findErr := s.findUserByID(ctx, user.id); findErr == nil {
			user = refreshed
		}
	}

	session, csrf, err := s.startSession(ctx, user.id)
	if err != nil {
		WriteError(w, err)
		return
	}
	setAuthCookies(w, s.cfg, session.token, csrf, session.expiresAt)
	writeJSON(w, http.StatusCreated, authResponse{User: userResponseFrom(user)})
}

func errRegistrationEmailNotAllowed() *Error {
	return newError(http.StatusForbidden, "This email address is not permitted for registration on this instance.")
}

func checkRegistrationPolicy(settings instance.Settings, invited bool) *Error {
	if invited && settings.AllowInvitationRegistration || !invited && settings.AllowPublicRegistration {
		return nil
	}
	if settings.AllowInvitationRegistration {
		return registrationInviteError(store.ErrRegistrationInviteInvalid)
	}
	return errRegistrationDisabled()
}
func registrationInviteError(err error) *Error {
	if errors.Is(err, store.ErrRegistrationInviteInvalid) {
		return newError(http.StatusForbidden, "a valid unused invitation for this email address is required")
	}
	return newError(http.StatusInternalServerError, "could not validate registration invitation")
}

func (s *server) login(w http.ResponseWriter, r *http.Request) {
	if err := validateOrigin(r, s.cfg.allowedOrigins); err != nil {
		WriteError(w, err)
		return
	}
	if wait := s.loginGuard.takeClient(clientip.LoginKey(r, s.loginProxies)); wait > 0 {
		s.loginGuard.deny(w, wait)
		return
	}
	if r.ContentLength > loginMaxBody {
		WriteError(w, newError(http.StatusRequestEntityTooLarge, "sign-in request is too large"))
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, loginMaxBody)
	decoder := json.NewDecoder(r.Body)
	var req loginRequest
	err := decoder.Decode(&req)
	if err == nil {
		// Require exactly one JSON value, including for chunked bodies.
		_, err = decoder.Token()
		if errors.Is(err, io.EOF) {
			err = nil
		} else if err == nil {
			err = errors.New("extra JSON input")
		}
	}
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			WriteError(w, newError(http.StatusRequestEntityTooLarge, "sign-in request is too large"))
			return
		}
		WriteError(w, newError(http.StatusBadRequest, "invalid request body"))
		return
	}
	ctx := r.Context()
	// Do not interpolate submitted identifiers, session data, or DB errors
	// into login diagnostics. Rate-limit reports contain aggregate counts only.
	private := *s
	private.orm = s.orm.Session(&gorm.Session{Logger: logger.Discard})
	user, err := private.findUserByLogin(ctx, req.Email)
	if err != nil {
		var authErr *Error
		if !errors.As(err, &authErr) || authErr.Status != http.StatusUnauthorized {
			WriteError(w, newError(http.StatusInternalServerError, "could not sign in"))
			return
		}
		key := s.loginGuard.hash("input:" + normalizedIdentity(req.Email))
		if wait := s.loginGuard.takeAccount(key); wait > 0 {
			s.loginGuard.deny(w, wait)
			return
		}
		WriteError(w, errInvalidCredentials())
		return
	}

	// Bound concurrent 19 MiB Argon2 computations independently of the
	// per-client and per-account budgets. Do not queue or penalize the account
	// when the password verifier is busy.
	select {
	case s.loginGuard.slots <- struct{}{}:
	default:
		s.loginGuard.deny(w, time.Second)
		return
	}
	key := s.loginGuard.hash("account:" + user.id)
	if wait := s.loginGuard.takeAccount(key); wait > 0 {
		<-s.loginGuard.slots
		s.loginGuard.deny(w, wait)
		return
	}
	ok, err := func() (bool, error) {
		defer func() { <-s.loginGuard.slots }()
		return verifyPassword(req.Password, user.passwordHash)
	}()
	if err != nil {
		s.loginGuard.refundAccount(key)
		WriteError(w, newError(http.StatusInternalServerError, "could not sign in"))
		return
	}
	if !ok {
		WriteError(w, errInvalidCredentials())
		return
	}
	if user.suspended {
		s.loginGuard.refundAccount(key)
		_ = private.deleteSessionsForUser(ctx, user.id)
		WriteError(w, errAccountSuspended())
		return
	}

	session, csrf, err := private.completePasswordLogin(ctx, user, req.MFACode)
	if !errors.Is(err, errTOTPInvalid) {
		s.loginGuard.refundAccount(key)
	}
	if err != nil {
		writeTOTPError(w, err)
		return
	}
	setAuthCookies(w, s.cfg, session.token, csrf, session.expiresAt)
	writeJSON(w, http.StatusOK, authResponse{User: userResponseFrom(user)})
}

func (s *server) me(w http.ResponseWriter, r *http.Request) {
	session, err := s.authenticatedSession(r)
	if err != nil {
		WriteError(w, err)
		return
	}

	ctx := r.Context()
	user, err := s.findUserByID(ctx, session.userID)
	if err != nil {
		WriteError(w, err)
		return
	}

	now := time.Now().UTC()
	if now.Sub(session.lastRotatedAt) >= sessionRotationAfter {
		token, err := newSessionToken()
		if err != nil {
			WriteError(w, errInternal(err))
			return
		}
		csrf, err := newCSRFToken()
		if err != nil {
			WriteError(w, errInternal(err))
			return
		}
		if err := s.updateSessionTokens(ctx, session.id, token, csrf, now); err != nil {
			WriteError(w, err)
			return
		}
		setAuthCookies(w, s.cfg, token, csrf, session.expiresAt)
	}

	writeJSON(w, http.StatusOK, authResponse{User: userResponseFrom(user)})
}

func (s *server) logout(w http.ResponseWriter, r *http.Request) {
	if err := validateOrigin(r, s.cfg.allowedOrigins); err != nil {
		WriteError(w, err)
		return
	}

	token, ok := sessionToken(r)
	if !ok {
		WriteError(w, errAuthenticationRequired())
		return
	}
	session, err := s.findSessionByToken(r.Context(), token)
	if err != nil {
		WriteError(w, err)
		return
	}
	if err := validateCSRF(r, session.csrfDigest); err != nil {
		WriteError(w, err)
		return
	}
	if err := s.deleteSession(r.Context(), session.id); err != nil {
		WriteError(w, err)
		return
	}
	clearAuthCookies(w, s.cfg)
	w.WriteHeader(http.StatusNoContent)
}

type startedSession struct {
	token     string
	expiresAt time.Time
}

func (s *server) startSession(ctx context.Context, userID string) (startedSession, string, error) {
	return s.startSessionFor(ctx, userID, s.webSessionLifetime())
}

// startSessionFor accepts a policy read made before acquiring database locks.
func (s *server) startSessionFor(ctx context.Context, userID string, lifetime time.Duration) (startedSession, string, error) {
	now := time.Now().UTC()
	return s.issueSessionUntil(ctx, userID, "", now, now.Add(lifetime))
}

func (s *server) issueSessionUntil(ctx context.Context, userID, identityID string, now, expiry time.Time) (startedSession, string, error) {
	token, err := newSessionToken()
	if err != nil {
		return startedSession{}, "", errInternal(err)
	}
	csrf, err := newCSRFToken()
	if err != nil {
		return startedSession{}, "", errInternal(err)
	}
	if err := s.createSessionUntil(ctx, userID, token, csrf, identityID, now, expiry); err != nil {
		return startedSession{}, "", err
	}
	return startedSession{token: token, expiresAt: expiry}, csrf, nil
}
