// Package plugincatalog installs signed, data-only extensions for the existing
// VersionLab renderer. It intentionally has no network or plugin execution API.
package plugincatalog

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"filippo.io/edwards25519"
	"github.com/Open-VCS/VersionLab/internal/brandmigration"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

const (
	MaxEnvelope         = 12 << 10
	maxManifest         = 8 << 10
	maxBundles          = 64
	maxPublishers       = 32
	maxExtensions       = 8
	MaxActiveExtensions = 64
	signingPrefix       = "VersionLab preview-plugin v1\x00"
)

var (
	ErrInvalid             = errors.New("invalid plugin package or publisher")
	ErrUntrusted           = errors.New("plugin publisher is not trusted")
	ErrUnexpectedPublisher = errors.New("package key does not match the selected publisher")
	ErrConflict            = errors.New("plugin state or file extension conflicts with the catalog")
	ErrCapacity            = errors.New("plugin catalog capacity reached")
	ErrMissing             = errors.New("plugin package or publisher not found")
	slug                   = regexp.MustCompile(`^[a-z][a-z0-9-]{0,47}$`)
	version                = regexp.MustCompile(`^(0|[1-9][0-9]{0,3})\.(0|[1-9][0-9]{0,3})\.(0|[1-9][0-9]{0,3})$`)
	extension              = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,15}$`)
	hexKey                 = regexp.MustCompile(`^[0-9a-f]{64}$`)
	// Protect built-in source/asset classification. Custom extensions only
	// select the Markdown UI for text already authorized and read by Go.
	reserved = strings.Fields("md markdown txt html htm svg png jpg jpeg gif webp bmp ico avif wav webm mp3 mp4 glb gltf obj uasset umap js jsx ts tsx py go rs java c h cpp cc cxx cs css sql sh xml json yaml yml toml pdf zip exe bin")
)

type Manifest struct {
	SchemaVersion int      `json:"schema_version"`
	ID            string   `json:"id"`
	Version       string   `json:"version"`
	Name          string   `json:"name"`
	Description   string   `json:"description"`
	Hook          string   `json:"hook"`
	Extensions    []string `json:"extensions"`
}

// Envelope carries the exact signed JSON bytes, not JSON reserialized by the
// client. Its public key identifies the publisher; it cannot grant trust.
type Envelope struct {
	PublicKey string `json:"public_key"`
	Manifest  string `json:"manifest"`
	Signature string `json:"signature"`
}

type Publisher struct {
	Fingerprint string `gorm:"size:64;primaryKey" json:"fingerprint"`
	Name        string `gorm:"size:96;not null" json:"name"`
	Trusted     bool   `gorm:"not null" json:"trusted"`
	PublicKey   string `gorm:"size:64;not null" json:"-"`
}

func (Publisher) TableName() string { return "preview_plugin_publishers" }

type bundleRow struct {
	ID          string `gorm:"size:64;primaryKey"`
	PublisherID string `gorm:"size:64;not null;index"`
	PluginID    string `gorm:"size:48;not null"`
	Manifest    string `gorm:"type:text;not null"`
	Signature   string `gorm:"size:128;not null"`
	Installed   bool   `gorm:"not null"`
	Enabled     bool   `gorm:"not null"`
}

func (bundleRow) TableName() string { return "preview_plugin_bundles" }

type aliasRow struct {
	Extension string `gorm:"size:16;primaryKey"`
	BundleID  string `gorm:"size:64;not null;index"`
}

func (aliasRow) TableName() string { return "preview_plugin_markdown_aliases" }

type mutationLock struct {
	ID         int   `gorm:"primaryKey;autoIncrement:false"`
	Generation int64 `gorm:"not null"`
}

func (mutationLock) TableName() string { return "preview_plugin_lock" }

func SchemaModels() []any {
	return []any{&Publisher{}, &bundleRow{}, &aliasRow{}, &mutationLock{}}
}

type Bundle struct {
	ID             string   `json:"id"`
	PublisherID    string   `json:"publisher_id"`
	Manifest       Manifest `json:"manifest"`
	Installed      bool     `json:"installed"`
	Enabled        bool     `json:"enabled"`
	ManifestDigest string   `json:"manifest_digest"`
}

type Catalog struct {
	Publishers []Publisher `json:"publishers"`
	Bundles    []Bundle    `json:"bundles"`
}

type Store struct{ db *gorm.DB }

func New(db *gorm.DB) Store {
	return Store{db: db.Session(&gorm.Session{Logger: logger.Discard})}
}

func (s Store) mutation(ctx context.Context, f func(*gorm.DB) error) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&mutationLock{ID: 1}).Error; err != nil {
			return err
		}
		// Updating the singleton serializes catalog operations across server
		// processes on all supported engines, including SQLite.
		if err := tx.Model(&mutationLock{}).Where("id=1").UpdateColumn("generation", gorm.Expr("generation + 1")).Error; err != nil {
			return err
		}
		return f(tx)
	})
}

func (s Store) List(ctx context.Context) (Catalog, error) {
	out := Catalog{Publishers: []Publisher{}, Bundles: []Bundle{}}
	if err := s.db.WithContext(ctx).Order("name, fingerprint").Limit(maxPublishers).Find(&out.Publishers).Error; err != nil {
		return out, err
	}
	var rows []bundleRow
	if err := s.db.WithContext(ctx).Order("plugin_id, id").Limit(maxBundles).Find(&rows).Error; err != nil {
		return out, err
	}
	for _, row := range rows {
		m, err := decodeManifest([]byte(row.Manifest))
		if err != nil {
			return out, err
		}
		out.Bundles = append(out.Bundles, Bundle{row.ID, row.PublisherID, m, row.Installed, row.Enabled, manifestDigest(row.Manifest)})
	}
	return out, nil
}

// MarkdownExtensions returns extension names only. Public clients receive no
// unpublished plugin metadata, public keys, or package bytes.
func (s Store) MarkdownExtensions(ctx context.Context) ([]string, error) {
	out := []string{}
	err := s.db.WithContext(ctx).Model(&aliasRow{}).Order("extension").Limit(MaxActiveExtensions).Pluck("extension", &out).Error
	return out, err
}

func cleanLabel(value string, max int) bool {
	return len(value) > 0 && len(value) <= max && utf8.ValidString(value) && strings.TrimSpace(value) == value &&
		strings.IndexFunc(value, unicode.IsControl) < 0
}

func publisherKey(value string) (ed25519.PublicKey, string, error) {
	if !hexKey.MatchString(value) {
		return nil, "", ErrInvalid
	}
	key, err := hex.DecodeString(value)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return nil, "", ErrInvalid
	}
	point, err := new(edwards25519.Point).SetBytes(key)
	if err != nil || !bytes.Equal(point.Bytes(), key) ||
		new(edwards25519.Point).MultByCofactor(point).Equal(edwards25519.NewIdentityPoint()) == 1 {
		return nil, "", ErrInvalid
	}
	hash := sha256.Sum256(key)
	return ed25519.PublicKey(key), hex.EncodeToString(hash[:]), nil
}

func decodeManifest(data []byte) (Manifest, error) {
	var m Manifest
	if len(data) == 0 || len(data) > maxManifest || !utf8.Valid(data) {
		return m, ErrInvalid
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if dec.Decode(&m) != nil || !errors.Is(dec.Decode(new(any)), io.EOF) || m.SchemaVersion != 1 ||
		!slug.MatchString(m.ID) || !version.MatchString(m.Version) || !cleanLabel(m.Name, 96) || !cleanLabel(m.Description, 512) ||
		m.Hook != "markdown-extension" || len(m.Extensions) == 0 || len(m.Extensions) > maxExtensions {
		return m, ErrInvalid
	}
	seen := make(map[string]bool, len(m.Extensions))
	for _, ext := range m.Extensions {
		if !extension.MatchString(ext) || slices.Contains(reserved, ext) || seen[ext] {
			return m, ErrInvalid
		}
		seen[ext] = true
	}
	return m, nil
}

func verify(key ed25519.PublicKey, data []byte, signature string) bool {
	if len(signature) != hex.EncodedLen(ed25519.SignatureSize) {
		return false
	}
	sig, err := hex.DecodeString(signature)
	return err == nil && (ed25519.Verify(key, append([]byte(signingPrefix), data...), sig) ||
		ed25519.Verify(key, append([]byte(brandmigration.PluginSigningContext), data...), sig))
}

func (s Store) Trust(ctx context.Context, publicKey, name string) error {
	_, id, err := publisherKey(publicKey)
	if err != nil || !cleanLabel(name, 96) {
		return ErrInvalid
	}
	return s.mutation(ctx, func(tx *gorm.DB) error {
		var current Publisher
		err := tx.Where("fingerprint=?", id).Take(&current).Error
		if err == nil {
			return tx.Model(&current).Updates(map[string]any{"trusted": true, "name": name}).Error
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		var count int64
		if err := tx.Model(&Publisher{}).Count(&count).Error; err != nil {
			return err
		}
		if count >= maxPublishers {
			return ErrCapacity
		}
		return tx.Create(&Publisher{id, name, true, publicKey}).Error
	})
}

func (s Store) Revoke(ctx context.Context, id string) error {
	if !hexKey.MatchString(id) {
		return ErrMissing
	}
	return s.mutation(ctx, func(tx *gorm.DB) error {
		stat := tx.Model(&Publisher{}).Where("fingerprint=?", id).UpdateColumn("trusted", false)
		if stat.Error != nil {
			return stat.Error
		}
		if stat.RowsAffected == 0 {
			// MySQL may report zero affected rows for an already revoked key.
			if err := tx.Where("fingerprint=?", id).Take(new(Publisher)).Error; err != nil {
				return missing(err)
			}
		}
		sub := tx.Model(&bundleRow{}).Select("id").Where("publisher_id=?", id)
		if err := tx.Where("bundle_id IN (?)", sub).Delete(&aliasRow{}).Error; err != nil {
			return err
		}
		return tx.Model(&bundleRow{}).Where("publisher_id=?", id).UpdateColumn("enabled", false).Error
	})
}

// ForgetPublisher removes a revoked, unreferenced key to free a catalog slot.
func (s Store) ForgetPublisher(ctx context.Context, id string) error {
	if !hexKey.MatchString(id) {
		return ErrMissing
	}
	return s.mutation(ctx, func(tx *gorm.DB) error {
		var p Publisher
		if err := tx.Where("fingerprint=?", id).Take(&p).Error; err != nil {
			return missing(err)
		}
		if p.Trusted {
			return ErrConflict
		}
		var count int64
		if err := tx.Model(&bundleRow{}).Where("publisher_id=?", id).Count(&count).Error; err != nil {
			return err
		}
		if count != 0 {
			return ErrConflict
		}
		return tx.Delete(&p).Error
	})
}

// RequireTrustedPublisher checks a selected key without changing catalog state.
// The import transaction checks it again; trust can change during a download.
func (s Store) RequireTrustedPublisher(ctx context.Context, fingerprint string) error {
	if !hexKey.MatchString(fingerprint) {
		return ErrInvalid
	}
	_, err := trustedPublisher(s.db.WithContext(ctx), fingerprint)
	return err
}

func (s Store) Import(ctx context.Context, input Envelope) error {
	return s.importPackage(ctx, input, "", nil)
}

func (s Store) ImportForPublisher(ctx context.Context, input Envelope, fingerprint string, authorize func(*gorm.DB) error) error {
	if !hexKey.MatchString(fingerprint) {
		return ErrInvalid
	}
	return s.importPackage(ctx, input, fingerprint, authorize)
}

func (s Store) importPackage(ctx context.Context, input Envelope, fingerprint string, authorize func(*gorm.DB) error) error {
	key, pubID, err := publisherKey(input.PublicKey)
	if err != nil || len(input.Manifest) > base64.StdEncoding.EncodedLen(maxManifest) {
		return ErrInvalid
	}
	if fingerprint != "" && pubID != fingerprint {
		return ErrUnexpectedPublisher
	}
	data, err := base64.StdEncoding.Strict().DecodeString(input.Manifest)
	if err != nil || !verify(key, data, input.Signature) {
		return ErrInvalid
	}
	m, err := decodeManifest(data)
	if err != nil {
		return err
	}
	hash := sha256.Sum256([]byte(pubID + ":" + m.ID + ":" + m.Version))
	return s.mutation(ctx, func(tx *gorm.DB) error {
		if authorize != nil {
			if err := authorize(tx); err != nil {
				return err
			}
		}
		if _, err := trustedPublisher(tx, pubID); err != nil {
			return err
		}
		id := hex.EncodeToString(hash[:])
		var prior bundleRow
		err := tx.Where("id=?", id).Take(&prior).Error
		if err == nil {
			if prior.Manifest != string(data) {
				return ErrConflict
			}
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		var count int64
		if err := tx.Model(&bundleRow{}).Count(&count).Error; err != nil {
			return err
		}
		if count >= maxBundles {
			return ErrCapacity
		}
		return tx.Create(&bundleRow{ID: id, PublisherID: pubID, PluginID: m.ID, Manifest: string(data), Signature: strings.ToLower(input.Signature)}).Error
	})
}

func missing(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrMissing
	}
	return err
}

func trustedPublisher(tx *gorm.DB, id string) (Publisher, error) {
	var p Publisher
	err := tx.Where("fingerprint=?", id).Take(&p).Error
	if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && !p.Trusted) {
		return p, ErrUntrusted
	}
	return p, err
}

func (s Store) Apply(ctx context.Context, id, action string) error {
	if !hexKey.MatchString(id) {
		return ErrMissing
	}
	return s.mutation(ctx, func(tx *gorm.DB) error {
		var row bundleRow
		if err := tx.Where("id=?", id).Take(&row).Error; err != nil {
			return missing(err)
		}
		switch action {
		case "forget":
			if row.Installed {
				return ErrConflict
			}
			return tx.Delete(&row).Error
		case "disable", "uninstall":
			if err := tx.Where("bundle_id=?", id).Delete(&aliasRow{}).Error; err != nil {
				return err
			}
			return tx.Model(&row).Updates(map[string]any{"enabled": false, "installed": row.Installed && action != "uninstall"}).Error
		case "install", "enable":
			m, err := verifiedManifest(tx, row)
			if err != nil {
				return err
			}
			if action == "install" {
				var count int64
				if err := tx.Model(&bundleRow{}).Where("publisher_id=? AND plugin_id=? AND id<>? AND installed=?", row.PublisherID, row.PluginID, id, true).Count(&count).Error; err != nil {
					return err
				}
				if count > 0 {
					return ErrConflict
				}
				return tx.Model(&row).UpdateColumn("installed", true).Error
			}
			if !row.Installed {
				return ErrConflict
			}
			if row.Enabled {
				return nil
			}
			if err := addAliases(tx, id, m.Extensions); err != nil {
				return err
			}
			return tx.Model(&row).UpdateColumn("enabled", true).Error
		default:
			return ErrInvalid
		}
	})
}

func manifestDigest(raw string) string {
	h := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(h[:])
}

func verifiedManifest(tx *gorm.DB, row bundleRow) (Manifest, error) {
	p, err := trustedPublisher(tx, row.PublisherID)
	if err != nil {
		return Manifest{}, err
	}
	key, fingerprint, keyErr := publisherKey(p.PublicKey)
	m, decodeErr := decodeManifest([]byte(row.Manifest))
	if keyErr != nil || fingerprint != row.PublisherID || decodeErr != nil || m.ID != row.PluginID ||
		!verify(key, []byte(row.Manifest), row.Signature) {
		return Manifest{}, ErrInvalid
	}
	return m, nil
}

func addAliases(tx *gorm.DB, id string, extensions []string) error {
	var count int64
	if err := tx.Model(&aliasRow{}).Count(&count).Error; err != nil {
		return err
	}
	if count+int64(len(extensions)) > MaxActiveExtensions {
		return ErrCapacity
	}
	for _, ext := range extensions {
		var claimed int64
		if err := tx.Model(&aliasRow{}).Where("extension=?", ext).Count(&claimed).Error; err != nil {
			return err
		}
		if claimed != 0 {
			return ErrConflict
		}
		if err := tx.Create(&aliasRow{ext, id}).Error; err != nil {
			return err
		}
	}
	return nil
}

// VersionReview describes the two packages and the state reviewed by an
// administrator. IDs alone are insufficient: an uninstalled version can be
// removed and imported again between the review and the switch.
type VersionReview struct {
	CurrentID     string `json:"current_id"`
	CurrentDigest string `json:"current_digest"`
	TargetDigest  string `json:"target_digest"`
	Enabled       *bool  `json:"enabled"`
}

// SwitchVersion replaces an installed version without an intermediate gap in
// the active profile, and retains the previous version for manual rollback.
func (s Store) SwitchVersion(ctx context.Context, id string, review VersionReview) error {
	if !hexKey.MatchString(id) {
		return ErrMissing
	}
	if !hexKey.MatchString(review.CurrentID) || !hexKey.MatchString(review.CurrentDigest) ||
		!hexKey.MatchString(review.TargetDigest) || review.Enabled == nil {
		return ErrInvalid
	}
	return s.mutation(ctx, func(tx *gorm.DB) error {
		var current, target bundleRow
		if err := tx.Where("id=?", id).Take(&target).Error; err != nil {
			return missing(err)
		}
		err := tx.Where("id=?", review.CurrentID).Take(&current).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrConflict
		}
		if err != nil {
			return err
		}
		if !current.Installed || target.Installed || target.Enabled || current.Enabled != *review.Enabled ||
			current.PublisherID != target.PublisherID || current.PluginID != target.PluginID ||
			manifestDigest(current.Manifest) != review.CurrentDigest || manifestDigest(target.Manifest) != review.TargetDigest {
			return ErrConflict
		}
		if _, err := verifiedManifest(tx, current); err != nil {
			return err
		}
		m, err := verifiedManifest(tx, target)
		if err != nil {
			return err
		}
		if err := tx.Where("bundle_id=?", current.ID).Delete(&aliasRow{}).Error; err != nil {
			return err
		}
		enabled := current.Enabled
		if enabled {
			if err := addAliases(tx, target.ID, m.Extensions); err != nil {
				return err
			}
		}
		if err := tx.Model(&current).Updates(map[string]any{"enabled": false, "installed": false}).Error; err != nil {
			return err
		}
		return tx.Model(&target).Updates(map[string]any{"enabled": enabled, "installed": true}).Error
	})
}
