package authapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Open-VCS/SourceLab/internal/clientip"
	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/Open-VCS/SourceLab/internal/websession"
	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const (
	passkeyBase            = "/api/v1/auth/passkeys"
	PasskeyStatusPath      = passkeyBase + "/status"
	PasskeyLoginStartPath  = passkeyBase + "/login/start"
	PasskeyLoginFinishPath = passkeyBase + "/login/finish"
	passkeyCookie          = "sourcelab_passkey_flow"
	passkeyLifetime        = 3 * time.Minute
	passkeyMaxBody         = 32 << 10
	passkeyLimit           = 10
)

type passkeyUser struct {
	id, username string
	credentials  []webauthn.Credential
}

func (u passkeyUser) WebAuthnID() []byte                         { return []byte(u.id) }
func (u passkeyUser) WebAuthnName() string                       { return u.username }
func (u passkeyUser) WebAuthnDisplayName() string                { return u.username }
func (u passkeyUser) WebAuthnCredentials() []webauthn.Credential { return u.credentials }

type passkeyProof struct {
	Name     string `json:"name"`
	Password string `json:"current_password"`
	Code     string `json:"code"`
}

type passkeyAssertion struct {
	Credential json.RawMessage `json:"credential"`
	Code       string          `json:"code,omitempty"`
}

type passkeySummary struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	RPID       string `json:"rp_id"`
	EnrolledAt int64  `json:"enrolled_at"`
	LastUsedAt int64  `json:"last_used_at"`
}

// passkeySummaryRow mirrors the web_passkeys projection used by the list
// endpoint. It is a persistence type and never crosses the HTTP boundary
// directly.
type passkeySummaryRow struct {
	ID         string `gorm:"column:id"`
	Name       string `gorm:"column:name"`
	RPID       string `gorm:"column:rp_id"`
	EnrolledAt int64  `gorm:"column:enrolled_at"`
	LastUsedAt int64  `gorm:"column:last_used_at"`
}

var errPasskeyProof = newError(http.StatusUnauthorized, "Could not verify this passkey. Start again or use your password.")
var errPasskeyInactive = newError(http.StatusServiceUnavailable, "Passkeys are not available on this instance.")

func (s *server) registerPasskeys(mux *http.ServeMux) {
	mux.HandleFunc("GET "+PasskeyStatusPath, s.passkeyStatus)
	mux.HandleFunc("GET "+passkeyBase, s.passkeyList)
	mux.HandleFunc("POST "+passkeyBase+"/enroll/start", s.passkeyEnrollStart)
	mux.HandleFunc("POST "+passkeyBase+"/enroll/finish", s.passkeyEnrollFinish)
	mux.HandleFunc("POST "+PasskeyLoginStartPath, s.passkeyLoginStart)
	mux.HandleFunc("POST "+PasskeyLoginFinishPath, s.passkeyLoginFinish)
	mux.HandleFunc("POST "+passkeyBase+"/{id}/remove", s.passkeyRemove)
}

func (s *server) passkeyRP() (*webauthn.WebAuthn, string) {
	if s.instanceManager == nil || s.instanceManager.Value(instanceconfig.WebPasskeysEnabledKey) != true {
		return nil, ""
	}
	u, err := url.Parse(s.cfg.publicURL)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return nil, ""
	}
	host := strings.ToLower(u.Hostname())
	if net.ParseIP(host) != nil || strings.HasSuffix(host, ".") || (u.Scheme != "https" && !(u.Scheme == "http" && host == "localhost")) {
		return nil, ""
	}
	authority := host
	if port := u.Port(); port != "" && !(port == "443" && u.Scheme == "https") && !(port == "80" && u.Scheme == "http") {
		authority = net.JoinHostPort(host, port)
	}
	origin := u.Scheme + "://" + authority
	wa, err := webauthn.New(&webauthn.Config{
		RPID: host, RPDisplayName: "SourceLab", RPOrigins: []string{origin},
		AttestationPreference: protocol.PreferNoAttestation,
		AuthenticatorSelection: protocol.AuthenticatorSelection{
			ResidentKey:      protocol.ResidentKeyRequirementRequired,
			UserVerification: protocol.VerificationRequired,
		},
	})
	if err != nil {
		return nil, ""
	}
	return wa, origin
}

func (s *server) passkeyStatus(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	wa, origin := s.passkeyRP()
	writeJSON(w, http.StatusOK, struct {
		Enabled bool   `json:"enabled"`
		Origin  string `json:"origin,omitempty"`
	}{wa != nil, origin})
}

func (s *server) passkeyCheck(w http.ResponseWriter, r *http.Request) *webauthn.WebAuthn {
	w.Header().Set("Cache-Control", "no-store")
	wa, origin := s.passkeyRP()
	if wa == nil {
		WriteError(w, errPasskeyInactive)
		return nil
	}
	if r.Header.Get("Origin") != origin {
		WriteError(w, newError(http.StatusForbidden, "Open SourceLab using its configured public URL to use passkeys."))
		return nil
	}
	if wait := s.loginGuard.takeClient(clientip.LoginKey(r, s.loginProxies)); wait > 0 {
		s.loginGuard.deny(w, wait)
		return nil
	}
	return wa
}

func passkeyJSON(w http.ResponseWriter, r *http.Request, target any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, passkeyMaxBody))
	dec.DisallowUnknownFields()
	if dec.Decode(target) != nil || !errors.Is(dec.Decode(new(any)), io.EOF) {
		return newError(http.StatusBadRequest, "Invalid passkey request.")
	}
	return nil
}

func passkeyID(raw []byte) string { sum := sha256.Sum256(raw); return hex.EncodeToString(sum[:]) }

func (s *server) newPasskeyChallenge(r *http.Request, tx *gorm.DB, purpose, binding, name string, options *webauthn.SessionData) (*http.Cookie, error) {
	now := time.Now().UTC()
	options.Expires = now.Add(passkeyLifetime)
	data, err := json.Marshal(options)
	if err != nil {
		return nil, err
	}
	raw, err := newSessionToken()
	if err != nil {
		return nil, err
	}
	db := tx.WithContext(r.Context())
	if err = db.Where("valid_until <= ?", now.Unix()).Delete(&store.WebPasskeyChallenge{}).Error; err != nil {
		return nil, err
	}
	if prior, e := r.Cookie(passkeyCookie); e == nil && websession.ValidRaw(prior.Value) {
		if err = db.Where("id=?", passkeyID([]byte(prior.Value))).Delete(&store.WebPasskeyChallenge{}).Error; err != nil {
			return nil, err
		}
	}
	row := store.WebPasskeyChallenge{ID: passkeyID([]byte(raw)), Purpose: purpose, Binding: binding, Options: string(data), Name: name, ValidUntil: options.Expires.Unix()}
	if err = db.Create(&row).Error; err != nil {
		return nil, err
	}
	return &http.Cookie{Name: passkeyCookie, Value: raw, Path: passkeyBase, HttpOnly: true, Secure: s.cfg.secureCookies, SameSite: http.SameSiteStrictMode, MaxAge: int(passkeyLifetime.Seconds())}, nil
}

func (s *server) passkeyChallenge(r *http.Request, purpose, binding string) (store.WebPasskeyChallenge, webauthn.SessionData, error) {
	var row store.WebPasskeyChallenge
	var data webauthn.SessionData
	c, e := r.Cookie(passkeyCookie)
	if e != nil || !websession.ValidRaw(c.Value) {
		return row, data, errPasskeyProof
	}
	e = s.orm.WithContext(r.Context()).Where("id=? AND purpose=? AND binding=? AND valid_until>?", passkeyID([]byte(c.Value)), purpose, binding, time.Now().Unix()).Take(&row).Error
	if errors.Is(e, gorm.ErrRecordNotFound) {
		return row, data, errPasskeyProof
	}
	if e != nil {
		return row, data, e
	}
	e = json.Unmarshal([]byte(row.Options), &data)
	return row, data, e
}

func (s *server) consumePasskeyChallenge(ctx context.Context, id string) error {
	x := s.orm.WithContext(ctx).Where("id=? AND valid_until>?", id, time.Now().Unix()).Delete(&store.WebPasskeyChallenge{})
	if x.Error != nil {
		return x.Error
	}
	if x.RowsAffected != 1 {
		return errPasskeyProof
	}
	return nil
}

func (s *server) passkeyPrivate(ctx context.Context) *server {
	copy := *s
	copy.orm = s.sessionStore(ctx).Session(&gorm.Session{Logger: logger.Discard})
	return &copy
}

func (s *server) passkeyActor(r *http.Request) (sessionRecord, userRecord, error) {
	sess, e := s.authenticatedSession(r)
	if e != nil {
		return sess, userRecord{}, e
	}
	if e = validateOrigin(r, s.cfg.allowedOrigins); e != nil {
		return sess, userRecord{}, e
	}
	if e = validateCSRF(r, sess.csrfDigest); e != nil {
		return sess, userRecord{}, e
	}
	u, e := s.findUserByID(r.Context(), sess.userID)
	if e == nil && !hasLocalPassword(u) {
		e = newError(http.StatusConflict, "This account has no local password. Manage sign-in with your identity provider.")
	}
	return sess, u, e
}

func (s *server) passkeyActorStillCurrent(r *http.Request, original sessionRecord) error {
	raw, ok := sessionToken(r)
	if !ok {
		return errAuthenticationRequired()
	}
	current, e := s.findSessionByToken(r.Context(), raw)
	if e != nil {
		return e
	}
	if current.id != original.id || current.csrfDigest != original.csrfDigest || !time.Now().Before(current.expiresAt) {
		return errAuthenticationRequired()
	}
	return nil
}

func (s *server) passkeyVerifyPassword(w http.ResponseWriter, r *http.Request, u userRecord, password string) bool {
	if len(password) == 0 || len(password) > 1024 {
		WriteError(w, errInvalidCredentials())
		return false
	}
	key := s.loginGuard.hash("account:" + u.id)
	if wait := s.loginGuard.takeAccount(key); wait > 0 {
		s.loginGuard.deny(w, wait)
		return false
	}
	select {
	case s.loginGuard.slots <- struct{}{}:
	default:
		s.loginGuard.refundAccount(key)
		s.loginGuard.deny(w, time.Second)
		return false
	}
	ok, e := verifyPassword(password, u.passwordHash)
	<-s.loginGuard.slots
	if e != nil || !ok {
		WriteError(w, errInvalidCredentials())
		return false
	}
	s.loginGuard.refundAccount(key)
	return true
}

func (s *server) passkeyFactor(ctx context.Context, id, proof string) error {
	f, e := s.state(ctx, id)
	if e != nil {
		return e
	}
	if f == nil || !f.Active {
		return nil
	}
	if strings.TrimSpace(proof) == "" {
		return errTOTPRequired
	}
	return s.useMFA(ctx, f, strings.TrimSpace(proof))
}

func (s *server) passkeyList(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	private := s.passkeyPrivate(r.Context())
	sess, e := private.authenticatedSession(r)
	if e != nil {
		writeTOTPError(w, e)
		return
	}
	rows := make([]passkeySummaryRow, 0)
	e = private.orm.Table("web_passkeys").Select("id,name,rp_id,enrolled_at,last_used_at").Where("user_id=?", sess.userID).Order("enrolled_at DESC,id").Scan(&rows).Error
	if e != nil {
		writeTOTPError(w, e)
		return
	}
	items := make([]passkeySummary, 0, len(rows))
	for _, row := range rows {
		items = append(items, passkeySummary{
			ID:         row.ID,
			Name:       row.Name,
			RPID:       row.RPID,
			EnrolledAt: row.EnrolledAt,
			LastUsedAt: row.LastUsedAt,
		})
	}
	writeJSON(w, http.StatusOK, struct {
		Items []passkeySummary `json:"items"`
	}{items})
}

func (s *server) passkeyEnrollStart(w http.ResponseWriter, r *http.Request) {
	wa := s.passkeyCheck(w, r)
	if wa == nil {
		return
	}
	private := s.passkeyPrivate(r.Context())
	sess, u, e := private.passkeyActor(r)
	if e != nil {
		writeTOTPError(w, e)
		return
	}
	var req passkeyProof
	if e = passkeyJSON(w, r, &req); e != nil {
		writeTOTPError(w, e)
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if len(req.Name) == 0 || len(req.Name) > 64 || !utf8.ValidString(req.Name) {
		WriteError(w, errInvalidOperation("Enter a passkey name of 1 to 64 bytes."))
		return
	}
	if !s.passkeyVerifyPassword(w, r, u, req.Password) {
		return
	}
	ctx := r.Context()
	var opts *protocol.CredentialCreation
	var cookie *http.Cookie
	e = private.mfaTransaction(ctx, u, func(tx *server) error {
		if e := tx.passkeyActorStillCurrent(r, sess); e != nil {
			return e
		}
		if e := tx.passkeyFactor(ctx, u.id, req.Code); e != nil {
			return e
		}
		var rows []store.WebPasskey
		if e := tx.orm.Where("user_id=? AND rp_id=?", u.id, wa.Config.RPID).Limit(passkeyLimit).Find(&rows).Error; e != nil {
			return e
		}
		if len(rows) >= passkeyLimit {
			return newError(http.StatusConflict, "Remove an existing passkey before adding another.")
		}
		user := passkeyUser{id: u.id, username: u.username}
		var exclusions []protocol.CredentialDescriptor
		for _, row := range rows {
			var c webauthn.Credential
			if e := json.Unmarshal([]byte(row.Credential), &c); e != nil {
				return e
			}
			exclusions = append(exclusions, c.Descriptor())
		}
		var options *webauthn.SessionData
		opts, options, e = wa.BeginRegistration(user, webauthn.WithExclusions(exclusions))
		if e != nil {
			return e
		}
		cookie, e = tx.newPasskeyChallenge(r, tx.orm, "enroll", sess.csrfDigest, req.Name, options)
		return e
	})
	if e != nil {
		writeTOTPError(w, e)
		return
	}
	http.SetCookie(w, cookie)
	writeJSON(w, http.StatusOK, opts)
}

func (s *server) passkeyEnrollFinish(w http.ResponseWriter, r *http.Request) {
	wa := s.passkeyCheck(w, r)
	if wa == nil {
		return
	}
	private := s.passkeyPrivate(r.Context())
	sess, u, e := private.passkeyActor(r)
	if e != nil {
		writeTOTPError(w, e)
		return
	}
	row, opts, e := private.passkeyChallenge(r, "enroll", sess.csrfDigest)
	if e != nil {
		writeTOTPError(w, e)
		return
	}
	var req passkeyAssertion
	if e = passkeyJSON(w, r, &req); e != nil {
		writeTOTPError(w, e)
		return
	}
	parsed, e := protocol.ParseCredentialCreationResponseBytes(req.Credential)
	if e != nil {
		WriteError(w, errPasskeyProof)
		return
	}
	key, e := wa.CreateCredential(passkeyUser{id: u.id, username: u.username}, opts, parsed)
	if e != nil || !key.Flags.UserVerified {
		WriteError(w, errPasskeyProof)
		return
	}
	raw, e := json.Marshal(key)
	if e != nil {
		writeTOTPError(w, e)
		return
	}
	record := store.WebPasskey{ID: passkeyID(key.ID), UserID: u.id, RPID: wa.Config.RPID, Name: row.Name, Credential: string(raw), EnrolledAt: time.Now().Unix()}
	ctx := r.Context()
	e = private.mfaTransaction(ctx, u, func(tx *server) error {
		if e := tx.passkeyActorStillCurrent(r, sess); e != nil {
			return e
		}
		if e := tx.consumePasskeyChallenge(ctx, row.ID); e != nil {
			return e
		}
		var n int64
		if e := tx.orm.Model(&store.WebPasskey{}).Where("user_id=? AND rp_id=?", u.id, wa.Config.RPID).Count(&n).Error; e != nil {
			return e
		}
		if n >= passkeyLimit {
			return newError(http.StatusConflict, "Remove an existing passkey before adding another.")
		}
		return tx.orm.Create(&record).Error
	})
	if e != nil {
		if errors.Is(e, gorm.ErrDuplicatedKey) {
			e = newError(http.StatusConflict, "This authenticator is already enrolled.")
		}
		writeTOTPError(w, e)
		return
	}
	writeJSON(w, http.StatusCreated, passkeySummary{ID: record.ID, Name: record.Name, RPID: record.RPID, EnrolledAt: record.EnrolledAt})
}

func (s *server) passkeyLoginStart(w http.ResponseWriter, r *http.Request) {
	wa := s.passkeyCheck(w, r)
	if wa == nil {
		return
	}
	opts, options, e := wa.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationRequired))
	if e != nil {
		writeTOTPError(w, e)
		return
	}
	private := s.passkeyPrivate(r.Context())
	c, e := private.newPasskeyChallenge(r, private.orm, "login", "", "", options)
	if e != nil {
		writeTOTPError(w, e)
		return
	}
	http.SetCookie(w, c)
	writeJSON(w, http.StatusOK, opts)
}

func (s *server) passkeyLoginFinish(w http.ResponseWriter, r *http.Request) {
	wa := s.passkeyCheck(w, r)
	if wa == nil {
		return
	}
	private := s.passkeyPrivate(r.Context())
	ctx := r.Context()
	row, opts, e := private.passkeyChallenge(r, "login", "")
	if e != nil {
		writeTOTPError(w, e)
		return
	}
	var req passkeyAssertion
	if e = passkeyJSON(w, r, &req); e != nil {
		writeTOTPError(w, e)
		return
	}
	parsed, e := protocol.ParseCredentialRequestResponseBytes(req.Credential)
	if e != nil {
		WriteError(w, errPasskeyProof)
		return
	}
	id := passkeyID(parsed.RawID)
	var found store.WebPasskey
	e = private.orm.Where("id=? AND rp_id=?", id, wa.Config.RPID).Take(&found).Error
	if e != nil {
		WriteError(w, errPasskeyProof)
		return
	}
	user, e := private.findUserByID(ctx, found.UserID)
	if e != nil || user.suspended || !hasLocalPassword(user) {
		WriteError(w, errPasskeyProof)
		return
	}
	key := s.loginGuard.hash("account:" + user.id)
	if wait := s.loginGuard.takeAccount(key); wait > 0 {
		s.loginGuard.deny(w, wait)
		return
	}
	lifetime := s.webSessionLifetime()
	var issued startedSession
	var csrf string
	e = private.mfaTransaction(ctx, user, func(tx *server) error {
		var live store.WebPasskey
		if e := tx.orm.Where("id=? AND user_id=? AND rp_id=?", id, user.id, wa.Config.RPID).Take(&live).Error; e != nil {
			return errPasskeyProof
		}
		var stored webauthn.Credential
		if e := json.Unmarshal([]byte(live.Credential), &stored); e != nil {
			return e
		}
		_, verified, e := wa.ValidatePasskeyLogin(func(raw, handle []byte) (webauthn.User, error) {
			if !bytes.Equal(raw, stored.ID) || !bytes.Equal(handle, []byte(user.id)) {
				return nil, errPasskeyProof
			}
			return passkeyUser{id: user.id, username: user.username, credentials: []webauthn.Credential{stored}}, nil
		}, opts, parsed)
		if e != nil || !verified.Flags.UserVerified || verified.Authenticator.CloneWarning {
			return errPasskeyProof
		}
		// Leave this short-lived assertion available for one additional
		// authenticator prompt, but never issue a session until it succeeds.
		if e = tx.passkeyFactor(ctx, user.id, req.Code); e != nil {
			return e
		}
		if e = tx.consumePasskeyChallenge(ctx, row.ID); e != nil {
			return e
		}
		data, e := json.Marshal(verified)
		if e != nil {
			return e
		}
		if e = tx.orm.Model(&store.WebPasskey{}).Where("id=? AND user_id=?", id, user.id).
			Updates(map[string]any{"credential": string(data), "last_used_at": time.Now().Unix()}).Error; e != nil {
			return e
		}
		issued, csrf, e = tx.startSessionFor(ctx, user.id, lifetime)
		return e
	})
	if e == nil || errors.Is(e, errTOTPRequired) {
		s.loginGuard.refundAccount(key)
	}
	if e != nil {
		writeTOTPError(w, e)
		return
	}
	setAuthCookies(w, s.cfg, issued.token, csrf, issued.expiresAt)
	writeJSON(w, http.StatusOK, authResponse{User: userResponseFrom(user)})
}

func (s *server) passkeyRemove(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if wait := s.loginGuard.takeClient(clientip.LoginKey(r, s.loginProxies)); wait > 0 {
		s.loginGuard.deny(w, wait)
		return
	}
	private := s.passkeyPrivate(r.Context())
	sess, u, e := private.passkeyActor(r)
	if e != nil {
		writeTOTPError(w, e)
		return
	}
	id := r.PathValue("id")
	if raw, e := hex.DecodeString(id); e != nil || len(raw) != 32 {
		WriteError(w, errInvalidOperation("Invalid passkey identifier."))
		return
	}
	var req passkeyProof
	if e = passkeyJSON(w, r, &req); e != nil {
		writeTOTPError(w, e)
		return
	}
	if !s.passkeyVerifyPassword(w, r, u, req.Password) {
		return
	}
	ctx := r.Context()
	e = private.mfaTransaction(ctx, u, func(tx *server) error {
		if e := tx.passkeyActorStillCurrent(r, sess); e != nil {
			return e
		}
		if e := tx.passkeyFactor(ctx, u.id, req.Code); e != nil {
			return e
		}
		x := tx.orm.Where("id=? AND user_id=?", id, u.id).Delete(&store.WebPasskey{})
		if x.Error != nil {
			return x.Error
		}
		if x.RowsAffected != 1 {
			return newError(http.StatusNotFound, "Passkey not found.")
		}
		return nil
	})
	if e != nil {
		writeTOTPError(w, e)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
