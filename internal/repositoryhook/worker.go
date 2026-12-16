package repositoryhook

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/mirrorbridge"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type postDelivery func(context.Context, Endpoint, Delivery, []byte, int64) (int, error)

func publicPost() postDelivery {
	transport := &http.Transport{
		DialContext:            mirrorbridge.PublicHTTPSDialContext,
		DisableKeepAlives:      true,
		DisableCompression:     true,
		TLSHandshakeTimeout:    5 * time.Second,
		ResponseHeaderTimeout:  8 * time.Second,
		MaxResponseHeaderBytes: 16 << 10,
	}
	return postWithTransport(transport)
}

func postWithTransport(transport http.RoundTripper) postDelivery {
	client := &http.Client{
		Transport:     transport,
		Timeout:       12 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return func(ctx context.Context, e Endpoint, d Delivery, secret []byte, timestamp int64) (int, error) {
		u, err := ValidateURL(e.URL)
		if err != nil {
			return 0, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, strings.NewReader(d.Payload))
		if err != nil {
			return 0, ErrEndpoint
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "SourceLab-Webhook/1")
		req.Header.Set("X-SourceLab-Event", d.Event)
		req.Header.Set("X-SourceLab-Delivery", d.ID)
		req.Header.Set("X-SourceLab-Timestamp", strconv.FormatInt(timestamp, 10))
		req.Header.Set("X-SourceLab-Signature", "sha256="+signature(secret, timestamp, d.ID, d.Payload))
		res, err := client.Do(req)
		if err != nil {
			if errors.Is(err, mirrorbridge.ErrPublicMirror) {
				return 0, ErrEndpoint
			}
			return 0, errors.New("receiver unavailable")
		}
		_ = res.Body.Close()
		return res.StatusCode, nil
	}
}

func signature(secret []byte, timestamp int64, id, payload string) string {
	m := hmac.New(sha256.New, secret)
	m.Write([]byte(strconv.FormatInt(timestamp, 10) + "." + id + "."))
	m.Write([]byte(payload))
	return hex.EncodeToString(m.Sum(nil))
}

var backoff = []time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour}

func (s *Service) Run(ctx context.Context, onError func()) {
	if s == nil {
		return
	}
	timer := time.NewTicker(2 * time.Second)
	defer timer.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		if worked, err := s.once(ctx); err == nil && worked {
			continue
		} else if err != nil && ctx.Err() == nil && onError != nil {
			onError()
		}
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
	}
}

func (s *Service) once(ctx context.Context) (bool, error) {
	if s.isDeliveryPaused() {
		return false, nil
	}
	db := s.db.WithContext(ctx).Session(&gorm.Session{Logger: logger.Discard})
	now := s.now().Unix()
	const due = "((state = 'queued' AND due_at <= ?) OR (" + expiredDeliveryLease + "))"
	var d Delivery
	err := db.Where(due, now, now).Order("due_at, id").Take(&d).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	lease := uuid.NewString()
	claimAttempts := d.Attempts + 1
	claim := db.Model(&Delivery{}).Where("id = ? AND "+due, d.ID, now, now).Where("attempts = ?", d.Attempts).
		Updates(map[string]any{"state": "sending", "lease_id": lease, "lease_until": now + 30, "attempts": claimAttempts})
	if claim.Error != nil || claim.RowsAffected != 1 {
		return false, claim.Error
	}
	restoreUnsent := func() (bool, error) {
		// Preserve an expired sending lease as well as an ordinary queued
		// state. The pause must not consume an attempt or change its retry.
		record := db.Model(&Delivery{}).Where("id=? AND lease_id=? AND attempts=?", d.ID, lease, claimAttempts).
			Updates(map[string]any{"state": d.State, "lease_id": d.LeaseID, "lease_until": d.LeaseUntil, "attempts": claimAttempts - 1})
		return false, record.Error
	}
	if s.isDeliveryPaused() {
		return restoreUnsent()
	}
	d.Attempts++
	state, reason, status, next := "failed", "", 0, int64(0)
	started := false
	lastAttempt := len(backoff) + 1
	if d.RetryFrom > 0 {
		lastAttempt = d.RetryFrom + 1
	}
	if d.Attempts > lastAttempt {
		reason = "attempts_exhausted"
	} else {
		var e Endpoint
		err := db.Where("id = ? AND (team_id <> '' OR (repository_id='' AND owner_id <> '') OR EXISTS(SELECT 1 FROM repositories r WHERE r.id=repository_webhooks.repository_id AND r.archived=FALSE AND r.provisioning_state='active'))", d.EndpointID).Take(&e).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			reason = "endpoint_unavailable"
		} else if err != nil {
			return false, err
		} else if d.RetryFrom > 0 && d.Event != Ping && !slices.Contains(eventNames(e.Subscriptions), d.Event) {
			reason = "subscription_unavailable"
		} else if allowed, err := s.authorizeDelivery(ctx, db, e, d); err != nil {
			return false, err
		} else if !allowed {
			reason = "subscription_unavailable"
		} else if key, err := s.secret(e); err != nil {
			reason = "key_unavailable"
		} else {
			if s.isDeliveryPaused() {
				return restoreUnsent()
			}
			started = true
			status, err = s.post(ctx, e, d, key, now)
			switch {
			case errors.Is(err, ErrEndpoint):
				reason = "destination_blocked"
			case err == nil && status >= 200 && status < 300:
				state = "delivered"
			case err != nil || status == 429 || status >= 500:
				reason = "receiver_unavailable"
				if d.RetryFrom == 0 && d.Attempts <= len(backoff) {
					state = "queued"
					next = s.now().Add(backoff[d.Attempts-1]).Unix()
				}
			default:
				reason = "receiver_rejected"
			}
		}
	}
	if !started && s.isDeliveryPaused() {
		return restoreUnsent()
	}
	return true, db.Model(&Delivery{}).Where("id=? AND lease_id=?", d.ID, lease).
		Updates(map[string]any{"state": state, "error": reason, "status_code": status, "due_at": next, "lease_id": "", "lease_until": 0}).Error
}

func (s *Service) authorizeDelivery(ctx context.Context, db *gorm.DB, e Endpoint, d Delivery) (bool, error) {
	if e.isSystem() {
		return systemDeliveryAllowed(db.WithContext(ctx), e, d)
	}
	if e.TeamID != "" {
		return teamNamespaceDeliveryAllowed(db.WithContext(ctx), e, d)
	}
	if d.Event != BranchTipChanged {
		return true, nil
	}
	return s.branchDeliveryAllowed(ctx, db, e, d)
}
