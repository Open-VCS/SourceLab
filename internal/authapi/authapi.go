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
	"database/sql"
	"encoding/json"
	"net/http"
	"time"

	"gorm.io/gorm"
)

type server struct {
	db  *sql.DB
	orm *gorm.DB
	cfg config
}

type registerRequest struct {
	Username string `json:"username"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type userResponse struct {
	ID        string `json:"id"`
	Username  string `json:"username"`
	Email     string `json:"email"`
	CreatedAt string `json:"created_at"`
}

type authResponse struct {
	User userResponse `json:"user"`
}

func userResponseFrom(record userRecord) userResponse {
	return userResponse{
		ID:        record.id,
		Username:  record.username,
		Email:     record.email,
		CreatedAt: record.createdAt.UTC().Format(time.RFC3339Nano),
	}
}

// Register installs the authentication routes on mux. Configuration is read
// from SOURCELAB_PUBLIC_URL and SOURCELAB_ALLOWED_ORIGINS.
func Register(mux *http.ServeMux, db *sql.DB) {
	newServer(db, loadConfig()).routes(mux)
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
	mux.HandleFunc("POST /api/v1/auth/register", s.register)
	mux.HandleFunc("POST /api/v1/auth/login", s.login)
	mux.HandleFunc("GET /api/v1/auth/me", s.me)
	mux.HandleFunc("POST /api/v1/auth/logout", s.logout)
	mux.HandleFunc("GET /api/v1/auth/lore-tokens", s.listLoreTokens)
	mux.HandleFunc("POST /api/v1/auth/lore-tokens", s.createLoreToken)
	mux.HandleFunc("DELETE /api/v1/auth/lore-tokens/{id}", s.revokeLoreToken)
}

// UserID resolves the authenticated user's ID from the session cookie. For
// unsafe methods it also enforces the session CSRF token and Origin, matching
// the previous authorize_request seam. Callers should map failures with
// WriteError.
func UserID(r *http.Request, db *sql.DB) (string, error) {
	return newServer(db, loadConfig()).userID(r)
}

func (s *server) userID(r *http.Request) (string, error) {
	session, err := s.authenticatedSession(r)
	if err != nil {
		return "", err
	}
	if requiresCSRF(r.Method) {
		if err := validateCSRF(r, session.csrfToken); err != nil {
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
	if time.Now().UTC().After(session.expiresAt) {
		_ = s.deleteSession(r.Context(), session.id)
		return sessionRecord{}, errAuthenticationRequired()
	}
	return session, nil
}

func (s *server) register(w http.ResponseWriter, r *http.Request) {
	if err := validateOrigin(r, s.cfg.allowedOrigins); err != nil {
		WriteError(w, err)
		return
	}

	var req registerRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		WriteError(w, newError(http.StatusBadRequest, "invalid request body"))
		return
	}
	if req.Username == "" || req.Email == "" || req.Password == "" {
		WriteError(w, errInvalidCredentials())
		return
	}

	ctx := r.Context()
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
	user, err := s.createUser(ctx, req.Username, req.Email, hash)
	if err != nil {
		WriteError(w, err)
		return
	}

	session, csrf, err := s.startSession(ctx, user.id)
	if err != nil {
		WriteError(w, err)
		return
	}
	setAuthCookies(w, s.cfg, session.token, csrf, session.expiresAt)
	writeJSON(w, http.StatusCreated, authResponse{User: userResponseFrom(user)})
}

func (s *server) login(w http.ResponseWriter, r *http.Request) {
	if err := validateOrigin(r, s.cfg.allowedOrigins); err != nil {
		WriteError(w, err)
		return
	}

	var req loginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		WriteError(w, newError(http.StatusBadRequest, "invalid request body"))
		return
	}

	ctx := r.Context()
	user, err := s.findUserByEmail(ctx, req.Email)
	if err != nil {
		WriteError(w, err)
		return
	}
	ok, err := verifyPassword(req.Password, user.passwordHash)
	if err != nil {
		WriteError(w, errInternal(err))
		return
	}
	if !ok {
		WriteError(w, errInvalidCredentials())
		return
	}

	session, csrf, err := s.startSession(ctx, user.id)
	if err != nil {
		WriteError(w, err)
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
		setAuthCookies(w, s.cfg, token, csrf, now.Add(sessionDuration))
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
	if err := validateCSRF(r, session.csrfToken); err != nil {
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
	token, err := newSessionToken()
	if err != nil {
		return startedSession{}, "", errInternal(err)
	}
	csrf, err := newCSRFToken()
	if err != nil {
		return startedSession{}, "", errInternal(err)
	}
	now := time.Now().UTC()
	if err := s.createSession(ctx, userID, token, csrf, now); err != nil {
		return startedSession{}, "", err
	}
	return startedSession{token: token, expiresAt: now.Add(sessionDuration)}, csrf, nil
}
