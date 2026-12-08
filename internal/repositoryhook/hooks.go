package repositoryhook

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/mirrorbridge"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	ReleasePublished = "release.published"
	Ping             = "ping"
	maxEndpoints     = 5
	maxQueue         = 50
)

var ErrCapacity = errors.New("webhook capacity reached")
var ErrEndpoint = errors.New("use a public HTTPS URL without credentials, query, or fragment")

type Endpoint struct {
	ID           string `gorm:"primaryKey;size:36" json:"id"`
	RepositoryID string `gorm:"not null;size:36;index" json:"-"`
	URL          string `gorm:"not null;size:2048" json:"url"`
	Secret       string `gorm:"not null;type:text" json:"-"`
	Dropped      uint64 `gorm:"not null" json:"dropped"`
}

func (Endpoint) TableName() string { return "repository_webhooks" }

type Delivery struct {
	ID         string `gorm:"primaryKey;size:36" json:"id"`
	EndpointID string `gorm:"not null;size:36;index" json:"-"`
	Event      string `gorm:"not null;size:40" json:"event"`
	Payload    string `gorm:"not null;type:text" json:"-"`
	State      string `gorm:"not null;size:16;index:idx_hook_due,priority:1" json:"state"`
	Attempts   int    `gorm:"not null" json:"attempts"`
	DueAt      int64  `gorm:"not null;index:idx_hook_due,priority:2" json:"next_attempt_unix"`
	CreatedAt  int64  `gorm:"not null;autoCreateTime:false" json:"created_unix"`
	LeaseUntil int64  `gorm:"not null;index" json:"-"`
	LeaseID    string `gorm:"not null;size:36" json:"-"`
	StatusCode int    `gorm:"not null" json:"status_code"`
	Error      string `gorm:"not null;size:32" json:"error"`
}

func (Delivery) TableName() string { return "repository_webhook_deliveries" }

type Release struct {
	ID       string `json:"id"`
	Version  string `json:"version"`
	BranchID string `json:"branch_id"`
	Revision string `json:"revision"`
}

type Payload struct {
	Event          string   `json:"event"`
	DeliveryID     string   `json:"delivery_id"`
	RepositoryID   string   `json:"repository_id"`
	RepositorySlug string   `json:"repository_slug"`
	OccurredAt     string   `json:"occurred_at"`
	Release        *Release `json:"release,omitempty"`
}

type Service struct {
	db   *gorm.DB
	aead cipher.AEAD
	post postDelivery
	now  func() time.Time
}

func New(db *gorm.DB, master []byte) *Service {
	if db == nil || len(master) < 16 {
		return nil
	}
	h := hmac.New(sha256.New, master)
	h.Write([]byte("SourceLab repository webhooks v1"))
	block, _ := aes.NewCipher(h.Sum(nil))
	aead, _ := cipher.NewGCM(block)
	return &Service{db: db, aead: aead, post: publicPost(), now: time.Now}
}

func ValidateURL(raw string) (string, error) {
	if len(raw) > 2048 || strings.ContainsAny(raw, "\t\r\n\\?#") {
		return "", ErrEndpoint
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Opaque != "" || u.User != nil ||
		u.Hostname() == "" || u.Port() != "" && u.Port() != "443" {
		return "", ErrEndpoint
	}
	for _, r := range u.Hostname() {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '-' || r == ':') {
			return "", ErrEndpoint
		}
	}
	if mirrorbridge.ValidateMirrorHTTPSHost(u.Hostname(), false) != nil {
		return "", ErrEndpoint
	}
	return u.String(), nil
}

func ValidSecret(secret string) bool {
	return len(secret) >= 32 && len(secret) <= 256 && !strings.ContainsAny(secret, "\x00\r\n")
}

func (s *Service) Create(tx *gorm.DB, repo, rawURL, secret string) (Endpoint, error) {
	u, err := ValidateURL(rawURL)
	if err != nil {
		return Endpoint{}, err
	}
	if !ValidSecret(secret) {
		return Endpoint{}, errors.New("supply a webhook signing secret of 32–256 bytes")
	}
	var count int64
	if err := tx.Model(&Endpoint{}).Where("repository_id = ?", repo).Count(&count).Error; err != nil {
		return Endpoint{}, err
	}
	if count >= maxEndpoints {
		return Endpoint{}, ErrCapacity
	}
	e := Endpoint{ID: uuid.NewString(), RepositoryID: repo, URL: u}
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return Endpoint{}, err
	}
	e.Secret = base64.RawStdEncoding.EncodeToString(s.aead.Seal(nonce, nonce, []byte(secret), []byte(e.ID+":"+repo)))
	return e, tx.Create(&e).Error
}

func (s *Service) secret(e Endpoint) ([]byte, error) {
	raw, err := base64.RawStdEncoding.DecodeString(e.Secret)
	if err != nil || len(raw) < s.aead.NonceSize() {
		return nil, errors.New("signing key unavailable")
	}
	n := s.aead.NonceSize()
	return s.aead.Open(nil, raw[:n], raw[n:], []byte(e.ID+":"+e.RepositoryID))
}

func (s *Service) Endpoints(ctx context.Context, repo string) ([]Endpoint, error) {
	out := []Endpoint{}
	err := s.db.WithContext(ctx).Where("repository_id = ?", repo).Order("id").Find(&out).Error
	return out, err
}

func (s *Service) List(ctx context.Context, endpoint string) ([]Delivery, error) {
	out := []Delivery{}
	err := s.db.WithContext(ctx).Where("endpoint_id = ?", endpoint).Order("created_at DESC, id").Limit(maxQueue).Find(&out).Error
	return out, err
}

func (s *Service) Delete(tx *gorm.DB, e Endpoint) error {
	if err := tx.Where("endpoint_id = ?", e.ID).Delete(&Delivery{}).Error; err != nil {
		return err
	}
	return tx.Delete(&e).Error
}

// Enqueue runs in the event writer's transaction. A full queue never blocks
// a release; persist a visible dropped count instead of silently losing it.
func (s *Service) Enqueue(tx *gorm.DB, payload Payload, only string) error {
	if s == nil {
		return nil
	}
	var endpoints []Endpoint
	q := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("repository_id = ?", payload.RepositoryID)
	if only != "" {
		q = q.Where("id = ?", only)
	}
	if err := q.Order("id").Find(&endpoints).Error; err != nil {
		return err
	}
	now := s.now().UTC()
	for _, e := range endpoints {
		var count int64
		if err := tx.Model(&Delivery{}).Where("endpoint_id = ?", e.ID).Count(&count).Error; err != nil {
			return err
		}
		if count >= maxQueue {
			var oldest Delivery
			err := tx.Where("endpoint_id = ? AND state IN ?", e.ID, []string{"delivered", "failed"}).
				Order("created_at, id").Take(&oldest).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				if only != "" {
					return ErrCapacity
				}
				if err := tx.Model(&e).UpdateColumn("dropped", gorm.Expr("dropped + 1")).Error; err != nil {
					return err
				}
				continue
			}
			if err != nil {
				return err
			}
			if err := tx.Delete(&oldest).Error; err != nil {
				return err
			}
		}
		id := uuid.NewString()
		payload.DeliveryID, payload.OccurredAt = id, now.Format(time.RFC3339Nano)
		body, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		job := Delivery{ID: id, EndpointID: e.ID, Event: payload.Event, Payload: string(body), State: "queued",
			DueAt: now.Unix(), CreatedAt: now.Unix()}
		if err := tx.Create(&job).Error; err != nil {
			return err
		}
	}
	return nil
}
