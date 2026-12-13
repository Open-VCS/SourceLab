package authapi

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/clientip"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/Open-VCS/SourceLab/internal/websession"
	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/google/uuid"
	"golang.org/x/oauth2"
	"gorm.io/gorm"
)

const (
	WebOIDCStatusPath   = "/api/v1/auth/oidc"
	WebOIDCStartPath    = "/api/v1/auth/oidc/start"
	WebOIDCCallbackPath = "/api/v1/auth/oidc/callback"
	WebOIDCCompletePath = "/api/v1/auth/oidc/complete"
	webOIDCUnlinkPath   = "/api/v1/auth/oidc/unlink"

	oidcBindingCookie = "__Host-sourcelab_oidc_flow"
	oidcPendingCookie = "__Host-sourcelab_oidc_pending"
	oidcFlowLife      = 5 * time.Minute
	oidcPendingLife   = 3 * time.Minute
	oidcSessionLimit  = 8 * time.Hour
	oidcMaxFlows      = 4096
	oidcLink          = "link"
	oidcSignIn        = "sign_in"
)

var oidcNetworkSlots = make(chan struct{}, 8)
var errOIDCFlow = newError(http.StatusUnauthorized, "External sign-in expired or is invalid. Start again.")
var errOIDCLinkExists = newError(http.StatusConflict, "This SourceLab account or external identity is already linked.")

type oidcRequest struct {
	Action   string `json:"action"`
	Password string `json:"password"`
	Factor   string `json:"factor"`
}

func (s *server) registerOIDC(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/auth/oidc", s.webOIDCStatus)
	mux.HandleFunc("POST /api/v1/auth/oidc/start", s.webOIDCStart)
	mux.HandleFunc("GET /api/v1/auth/oidc/callback", s.webOIDCCallback)
	mux.HandleFunc("POST /api/v1/auth/oidc/complete", s.webOIDCComplete)
	mux.HandleFunc("POST /api/v1/auth/oidc/unlink", s.webOIDCUnlink)
}

func oidcHeaders(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
}

func oidcCookie(w http.ResponseWriter, name, value string, age time.Duration) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/", HttpOnly: true, Secure: true,
		SameSite: http.SameSiteLaxMode, MaxAge: int(age.Seconds())})
}

func oidcCookieToken(r *http.Request, name string) string {
	if c, err := r.Cookie(name); err == nil && websession.ValidRaw(c.Value) {
		return c.Value
	}
	return ""
}

func oidcRequestBody(w http.ResponseWriter, r *http.Request) (oidcRequest, error) {
	var in oidcRequest
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, loginMaxBody))
	d.DisallowUnknownFields()
	if d.Decode(&in) != nil || !errors.Is(d.Decode(new(any)), io.EOF) || len(in.Password) > 1024 || len(in.Factor) > 35 {
		return in, newError(http.StatusBadRequest, "Invalid external authentication request.")
	}
	return in, nil
}

func (s *server) oidcPostAllowed(w http.ResponseWriter, r *http.Request) bool {
	if got := r.Header.Get("Origin"); got == "" || got != strings.TrimRight(s.cfg.publicURL, "/") {
		WriteError(w, errOrigin("external sign-in requires the configured SourceLab origin"))
		return false
	}
	if wait := s.loginGuard.takeClient(clientip.LoginKey(r, s.loginProxies)); wait > 0 {
		s.loginGuard.deny(w, wait)
		return false
	}
	return true
}

func (s *server) oidcFlowInsert(ctx context.Context, f store.WebOIDCFlow) error {
	db := s.sessionStore(ctx)
	if err := db.Where("expires_unix <= ?", time.Now().Unix()).Delete(&store.WebOIDCFlow{}).Error; err != nil {
		return err
	}
	var count int64
	if err := db.Model(&store.WebOIDCFlow{}).Count(&count).Error; err != nil || count >= oidcMaxFlows {
		return errInvalidOIDCProvider
	}
	return db.Create(&f).Error
}

func (s *server) oidcPending(ctx context.Context, cfg oidcSettings, r *http.Request) (store.WebOIDCFlow, error) {
	var f store.WebOIDCFlow
	token := oidcCookieToken(r, oidcPendingCookie)
	if !cfg.active() || token == "" {
		return f, errOIDCFlow
	}
	id := oidcDigest("pending", token)
	if err := s.sessionStore(ctx).Where("id=? AND pending=TRUE AND realm=? AND expires_unix>?", id, cfg.realm(), time.Now().Unix()).Take(&f).Error; err != nil {
		return f, errOIDCFlow
	}
	return f, nil
}

func (s *server) oidcSessionAllowed(ctx context.Context, session sessionRecord) bool {
	cfg := s.currentWebOIDC()
	if !cfg.active() {
		return false
	}
	var row store.WebOIDCIdentity
	err := s.sessionStore(ctx).Select("id").Where("id=? AND user_id=? AND realm=?",
		session.externalIdentityID, session.userID, cfg.realm()).Take(&row).Error
	return err == nil
}

func (s *server) webOIDCStatus(w http.ResponseWriter, r *http.Request) {
	oidcHeaders(w)
	cfg := s.currentWebOIDC()
	result := struct {
		Enabled bool   `json:"enabled"`
		Linked  bool   `json:"linked"`
		Pending string `json:"pending,omitempty"`
	}{Enabled: cfg.active()}
	actor, actorErr := s.authenticatedSession(r)
	if actorErr == nil {
		var n int64
		if err := s.sessionStore(r.Context()).Model(&store.WebOIDCIdentity{}).Where("user_id=?", actor.userID).Count(&n).Error; err != nil {
			writeTOTPError(w, err)
			return
		}
		result.Linked = n == 1
	}
	if pending, err := s.oidcPending(r.Context(), cfg, r); err == nil {
		if pending.Action == oidcSignIn && actorErr != nil || pending.Action == oidcLink && actorErr == nil &&
			pending.UserID == actor.userID && pending.SessionID == actor.id {
			result.Pending = pending.Action
		}
	}
	writeJSON(w, http.StatusOK, result)
}

// Browser linking and unlinking are security-sensitive account changes. Require
// the existing local password and factor, not just possession of a session.
func (s *server) webOIDCStepUp(w http.ResponseWriter, r *http.Request, in oidcRequest, act func(*server, sessionRecord, string) error) error {
	ctx := r.Context()
	actor, err := s.authenticatedSession(r)
	if err != nil {
		return err
	}
	if err := validateCSRF(r, actor.csrfDigest); err != nil {
		return err
	}
	private := *s
	private.orm = s.sessionStore(ctx)
	user, err := private.findUserByID(ctx, actor.userID)
	if err != nil {
		return err
	}
	select {
	case s.loginGuard.slots <- struct{}{}:
	default:
		s.loginGuard.deny(w, time.Second)
		return nil
	}
	budget := s.loginGuard.hash("account:" + actor.userID)
	if wait := s.loginGuard.takeAccount(budget); wait > 0 {
		<-s.loginGuard.slots
		s.loginGuard.deny(w, wait)
		return nil
	}
	valid, checkErr := func() (bool, error) {
		defer func() { <-s.loginGuard.slots }()
		return verifyPassword(in.Password, user.passwordHash)
	}()
	if checkErr != nil || !valid {
		return errInvalidCredentials()
	}
	err = private.mfaTransaction(ctx, user, func(tx *server) error {
		if err := tx.currentOIDCActor(r, actor); err != nil {
			return err
		}
		state, err := tx.state(ctx, actor.userID)
		if err != nil {
			return err
		}
		marker := user.passwordHash
		if state != nil && state.Active {
			if in.Factor == "" {
				return errTOTPRequired
			}
			if err := tx.useMFA(ctx, state, in.Factor); err != nil {
				return err
			}
			marker += "\x00" + state.EncryptedSecret
		}
		return act(tx, actor, oidcDigest("local-proof", marker))
	})
	if !errors.Is(err, errTOTPInvalid) {
		s.loginGuard.refundAccount(budget)
	}
	return err
}

func (s *server) currentOIDCActor(r *http.Request, actor sessionRecord) error {
	current, err := s.authenticatedSession(r)
	if err != nil || current.id != actor.id || current.userID != actor.userID {
		return errAuthenticationRequired()
	}
	return nil
}

func (s *server) webOIDCStart(w http.ResponseWriter, r *http.Request) {
	oidcHeaders(w)
	cfg := s.currentWebOIDC()
	if !cfg.active() {
		WriteError(w, newError(http.StatusNotFound, "External web sign-in is not configured."))
		return
	}
	if !s.oidcPostAllowed(w, r) {
		return
	}
	in, err := oidcRequestBody(w, r)
	if err != nil || in.Action != oidcSignIn && in.Action != oidcLink ||
		in.Action == oidcSignIn && (in.Password != "" || in.Factor != "") {
		WriteError(w, newError(http.StatusBadRequest, "Invalid external authentication request."))
		return
	}
	if in.Action == oidcLink && s.instanceManager.ReadOnlyMode() {
		WriteError(w, newError(http.StatusForbidden, "This SourceLab instance is read-only."))
		return
	}
	if in.Action == oidcSignIn {
		if _, err := s.authenticatedSession(r); err == nil {
			WriteError(w, newError(http.StatusConflict, "Sign out of SourceLab before starting another sign-in."))
			return
		}
	} else {
		actor, err := s.authenticatedSession(r)
		if err != nil {
			writeTOTPError(w, err)
			return
		}
		if err := validateCSRF(r, actor.csrfDigest); err != nil {
			WriteError(w, err)
			return
		}
	}
	select {
	case oidcNetworkSlots <- struct{}{}:
		defer func() { <-oidcNetworkSlots }()
	default:
		WriteError(w, newError(http.StatusServiceUnavailable, "External sign-in is busy. Try again."))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	_, _, oauth, err := s.discoverWebOIDC(ctx, cfg)
	if err != nil {
		WriteError(w, newError(http.StatusServiceUnavailable, "External sign-in provider unavailable. Use local sign-in or try again."))
		return
	}
	raw, rawErr := newURLSafeToken()
	binder, binderErr := newURLSafeToken()
	nonce, nonceErr := newURLSafeToken()
	if rawErr != nil || binderErr != nil || nonceErr != nil {
		WriteError(w, newError(http.StatusInternalServerError, "Could not start external sign-in."))
		return
	}
	flow := store.WebOIDCFlow{ID: oidcDigest("state", raw), Binding: oidcDigest("binding", binder), Realm: cfg.realm(),
		Action: in.Action, Nonce: nonce, Verifier: oauth2.GenerateVerifier(), ExpiresUnix: time.Now().Add(oidcFlowLife).Unix()}
	opts := []oauth2.AuthCodeOption{oauth2.S256ChallengeOption(flow.Verifier), oidc.Nonce(nonce)}
	if in.Action == oidcLink {
		opts = append(opts, oauth2.SetAuthURLParam("prompt", "login"))
	}
	if in.Action == oidcLink {
		stored := false
		err = s.webOIDCStepUp(w, r, in, func(tx *server, actor sessionRecord, localProof string) error {
			flow.UserID, flow.SessionID, flow.LocalProof = actor.userID, actor.id, localProof
			var count int64
			if err := tx.sessionStore(ctx).Model(&store.WebOIDCIdentity{}).Where("user_id=?", actor.userID).Count(&count).Error; err != nil {
				return err
			}
			if count != 0 {
				return errOIDCLinkExists
			}
			err := tx.oidcFlowInsert(ctx, flow)
			stored = err == nil
			return err
		})
		if err != nil {
			writeTOTPError(w, err)
			return
		}
		if !stored {
			return // The shared login limiter already wrote an HTTP response.
		}
	} else if err := s.oidcFlowInsert(ctx, flow); err != nil {
		WriteError(w, newError(http.StatusServiceUnavailable, "Could not start external sign-in. Try again."))
		return
	}
	oidcCookie(w, oidcPendingCookie, "", -time.Second)
	oidcCookie(w, oidcBindingCookie, binder, oidcFlowLife)
	writeJSON(w, http.StatusOK, map[string]string{"authorization_url": oauth.AuthCodeURL(raw, opts...)})
}

func (s *server) webOIDCCallback(w http.ResponseWriter, r *http.Request) {
	oidcHeaders(w)
	deny := func() { http.Redirect(w, r, "/sign-in?oidc=failed", http.StatusSeeOther) }
	cfg := s.currentWebOIDC()
	values := r.URL.Query()
	raw, binder := values.Get("state"), oidcCookieToken(r, oidcBindingCookie)
	if !cfg.active() || binder == "" || !websession.ValidRaw(raw) || len(values["state"]) != 1 {
		deny()
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	db := s.sessionStore(ctx)
	var f store.WebOIDCFlow
	id, binding := oidcDigest("state", raw), oidcDigest("binding", binder)
	if err := db.Where("id=? AND pending=FALSE AND realm=? AND expires_unix>?", id, cfg.realm(), time.Now().Unix()).Take(&f).Error; err != nil ||
		subtle.ConstantTimeCompare([]byte(f.Binding), []byte(binding)) != 1 {
		deny()
		return
	}
	if f.Action == oidcLink && s.instanceManager.ReadOnlyMode() {
		deny()
		return
	}
	claimed := db.Where("id=? AND binding=? AND pending=FALSE AND expires_unix>?", id, binding, time.Now().Unix()).Delete(&store.WebOIDCFlow{})
	if claimed.Error != nil || claimed.RowsAffected != 1 {
		deny()
		return
	}
	oidcCookie(w, oidcBindingCookie, "", -time.Second)
	code := values.Get("code")
	if values.Get("error") != "" || code == "" || len(code) > 8192 || len(values["code"]) != 1 ||
		(values.Has("iss") && (len(values["iss"]) != 1 || values.Get("iss") != cfg.issuer)) {
		deny()
		return
	}
	select {
	case oidcNetworkSlots <- struct{}{}:
		defer func() { <-oidcNetworkSlots }()
	default:
		deny()
		return
	}
	providerCtx, provider, oauth, err := s.discoverWebOIDC(ctx, cfg)
	if err != nil {
		deny()
		return
	}
	token, err := oauth.Exchange(providerCtx, code, oauth2.VerifierOption(f.Verifier))
	if err != nil {
		deny()
		return
	}
	idToken, err := verifiedWebOIDCToken(providerCtx, cfg, provider, token, f.Nonce)
	if err != nil {
		deny()
		return
	}
	f.Subject = oidcDigest("subject", cfg.realm()+"\x00"+idToken.Subject)
	if f.Action == oidcSignIn {
		var identity store.WebOIDCIdentity
		if err := db.Where("realm=? AND subject=?", f.Realm, f.Subject).Take(&identity).Error; err != nil {
			deny()
			return
		}
		f.UserID, f.IdentityID = identity.UserID, identity.ID
	} else if f.Action != oidcLink || f.UserID == "" || f.SessionID == "" || f.LocalProof == "" {
		deny()
		return
	}
	pending, err := newURLSafeToken()
	if err != nil {
		deny()
		return
	}
	f.ID, f.Binding, f.Nonce, f.Verifier, f.Pending = oidcDigest("pending", pending), "", "", "", true
	f.TokenExpiry = idToken.Expiry.Unix()
	f.ExpiresUnix = min(time.Now().Add(oidcPendingLife).Unix(), f.TokenExpiry)
	if f.ExpiresUnix <= time.Now().Unix() || s.oidcFlowInsert(ctx, f) != nil {
		deny()
		return
	}
	// After the cross-site request, return to a public same-origin page; a
	// same-origin POST can then read the original Strict session/CSRF cookies.
	oidcCookie(w, oidcPendingCookie, pending, oidcPendingLife)
	http.Redirect(w, r, "/sign-in?oidc=continue", http.StatusSeeOther)
}

func (s *server) takeOIDCCompletion(ctx context.Context, f store.WebOIDCFlow) error {
	claimed := s.sessionStore(ctx).Where("id=? AND pending=TRUE AND expires_unix>?", f.ID, time.Now().Unix()).Delete(&store.WebOIDCFlow{})
	if claimed.Error != nil || claimed.RowsAffected != 1 {
		return errOIDCFlow
	}
	return nil
}

func (s *server) webOIDCComplete(w http.ResponseWriter, r *http.Request) {
	oidcHeaders(w)
	if !s.oidcPostAllowed(w, r) {
		return
	}
	cfg := s.currentWebOIDC()
	f, err := s.oidcPending(r.Context(), cfg, r)
	if err != nil {
		writeTOTPError(w, err)
		return
	}
	if f.Action == oidcLink && s.instanceManager.ReadOnlyMode() {
		WriteError(w, newError(http.StatusForbidden, "This SourceLab instance is read-only."))
		return
	}
	in, err := oidcRequestBody(w, r)
	if err != nil || in.Action != f.Action || in.Password != "" || f.Action == oidcLink && in.Factor != "" {
		WriteError(w, newError(http.StatusBadRequest, "Invalid external authentication request."))
		return
	}
	ctx := r.Context()
	private := *s
	private.orm = s.sessionStore(ctx)
	user, err := private.findUserByID(ctx, f.UserID)
	if err != nil {
		writeTOTPError(w, errOIDCFlow)
		return
	}
	var out startedSession
	var csrf string
	var actor sessionRecord
	if f.Action == oidcLink {
		actor, err = s.authenticatedSession(r)
		if err != nil || actor.id != f.SessionID || actor.userID != f.UserID {
			writeTOTPError(w, errOIDCFlow)
			return
		}
		if err := validateCSRF(r, actor.csrfDigest); err != nil {
			WriteError(w, err)
			return
		}
	} else {
		if _, err := s.authenticatedSession(r); err == nil {
			WriteError(w, newError(http.StatusConflict, "Sign out of SourceLab before completing another sign-in."))
			return
		}
	}
	budget := s.loginGuard.hash("account:" + f.UserID)
	if wait := s.loginGuard.takeAccount(budget); wait > 0 {
		s.loginGuard.deny(w, wait)
		return
	}
	// Configuration audits can write to the database while holding the
	// configuration lock. Capture the lifetime before the account transaction.
	lifetime := min(s.webSessionLifetime(), oidcSessionLimit)
	err = private.mfaTransaction(ctx, user, func(tx *server) error {
		if policy := tx.currentWebOIDC(); !policy.active() || policy.realm() != f.Realm {
			return errOIDCFlow
		}
		state, err := tx.state(ctx, f.UserID)
		if err != nil {
			return err
		}
		if f.Action == oidcLink {
			if err := tx.currentOIDCActor(r, actor); err != nil {
				return err
			}
			marker := user.passwordHash
			if state != nil && state.Active {
				marker += "\x00" + state.EncryptedSecret
			}
			if subtle.ConstantTimeCompare([]byte(f.LocalProof), []byte(oidcDigest("local-proof", marker))) != 1 {
				return errOIDCFlow
			}
			if err := tx.takeOIDCCompletion(ctx, f); err != nil {
				return err
			}
			row := store.WebOIDCIdentity{ID: uuid.NewString(), UserID: f.UserID, Realm: f.Realm, Subject: f.Subject}
			if err := tx.sessionStore(ctx).Create(&row).Error; err != nil {
				if isUniqueViolation(err) {
					return errOIDCLinkExists
				}
				return err
			}
			return nil
		}
		var linked store.WebOIDCIdentity
		if err := tx.sessionStore(ctx).Where("id=? AND realm=? AND subject=? AND user_id=?", f.IdentityID, f.Realm, f.Subject, f.UserID).Take(&linked).Error; err != nil {
			return errOIDCFlow
		}
		if state != nil && state.Active {
			if in.Factor == "" {
				return errTOTPRequired
			}
			if err := tx.useMFA(ctx, state, in.Factor); err != nil {
				return err
			}
		}
		if err := tx.takeOIDCCompletion(ctx, f); err != nil {
			return err
		}
		now := time.Now().UTC()
		out.expiresAt = time.Unix(min(now.Add(lifetime).Unix(), f.TokenExpiry), 0).UTC()
		if out.expiresAt.Sub(now) < time.Second {
			return errOIDCFlow
		}
		out.token, err = newSessionToken()
		if err != nil {
			return err
		}
		csrf, err = newCSRFToken()
		if err != nil {
			return err
		}
		return tx.createSessionUntil(ctx, f.UserID, out.token, csrf, linked.ID, now, out.expiresAt)
	})
	if !errors.Is(err, errTOTPInvalid) {
		s.loginGuard.refundAccount(budget)
	}
	if err != nil {
		writeTOTPError(w, err)
		return
	}
	oidcCookie(w, oidcPendingCookie, "", -time.Second)
	if f.Action == oidcSignIn {
		setAuthCookies(w, s.cfg, out.token, csrf, out.expiresAt)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) webOIDCUnlink(w http.ResponseWriter, r *http.Request) {
	oidcHeaders(w)
	if !s.oidcPostAllowed(w, r) {
		return
	}
	in, err := oidcRequestBody(w, r)
	if err != nil || in.Action != "" {
		WriteError(w, newError(http.StatusBadRequest, "Invalid external authentication request."))
		return
	}
	acted := false
	err = s.webOIDCStepUp(w, r, in, func(tx *server, actor sessionRecord, _ string) error {
		db := tx.sessionStore(r.Context())
		var identity store.WebOIDCIdentity
		if err := db.Where("user_id=?", actor.userID).Take(&identity).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errNotFound("linked external identity")
			}
			return err
		}
		if err := db.Where("id=? AND user_id=?", identity.ID, actor.userID).Delete(&store.WebOIDCIdentity{}).Error; err != nil {
			return err
		}
		if err := db.Where("external_identity_id=? AND user_id=?", identity.ID, actor.userID).Delete(&sessionRow{}).Error; err != nil {
			return err
		}
		acted = true
		return nil
	})
	if err != nil {
		writeTOTPError(w, err)
		return
	}
	if acted {
		oidcCookie(w, oidcPendingCookie, "", -time.Second)
		w.WriteHeader(http.StatusNoContent)
	}
}
