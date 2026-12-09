package plugincatalog

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func openCatalog(t *testing.T) Store {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "catalog.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sql, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sql.Close() })
	if err := db.AutoMigrate(SchemaModels()...); err != nil {
		t.Fatal(err)
	}
	return New(db)
}

func signingKey(t *testing.T) (string, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(pub), priv
}

func fixtureManifest() Manifest {
	return Manifest{SchemaVersion: 1, ID: "notes", Version: "1.0.0", Name: "Notes", Description: "Safe Markdown preview", Hook: "markdown-extension", Extensions: []string{"notes"}}
}

func sign(t *testing.T, key string, priv ed25519.PrivateKey, input any) Envelope {
	t.Helper()
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	return Envelope{key, base64.StdEncoding.EncodeToString(raw), hex.EncodeToString(ed25519.Sign(priv, append([]byte(signingPrefix), raw...)))}
}

func readCatalog(t *testing.T, s Store) Catalog {
	t.Helper()
	out, err := s.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func aliases(t *testing.T, s Store, want ...string) {
	t.Helper()
	got, err := s.MarkdownExtensions(t.Context())
	if !slices.Equal(got, want) || err != nil {
		t.Fatalf("read aliases: %v (%v), want %v", got, err, want)
	}
}

func TestVerifiedPluginLifecycleAndRevocation(t *testing.T) {
	s := openCatalog(t)
	key, p := signingKey(t)
	m := fixtureManifest()
	input := sign(t, key, p, m)
	ctx := t.Context()
	if err := s.Import(ctx, input); !errors.Is(err, ErrUntrusted) {
		t.Fatalf("untrusted import: %v", err)
	}
	if err := s.Trust(ctx, key, "Example publisher"); err != nil {
		t.Fatal(err)
	}
	if err := s.Import(ctx, input); err != nil {
		t.Fatal(err)
	}
	out := readCatalog(t, s)
	if len(out.Bundles) != 1 || out.Bundles[0].Installed || out.Bundles[0].Enabled || len(out.Publishers) != 1 {
		t.Fatalf("import altered active state: %+v", out)
	}
	bundle, publisher := out.Bundles[0].ID, out.Publishers[0].Fingerprint
	if err := s.Apply(ctx, bundle, "enable"); !errors.Is(err, ErrConflict) {
		t.Fatalf("enable not installed: %v", err)
	}
	if err := s.Apply(ctx, bundle, "install"); err != nil {
		t.Fatal(err)
	}
	aliases(t, s)
	if err := s.Apply(ctx, bundle, "enable"); err != nil {
		t.Fatal(err)
	}
	aliases(t, s, "notes")
	s = New(s.db) // Reopening a service does not reset decisions.
	aliases(t, s, "notes")
	if err := s.Revoke(ctx, publisher); err != nil {
		t.Fatal(err)
	}
	aliases(t, s)
	if err := s.Apply(ctx, bundle, "enable"); !errors.Is(err, ErrUntrusted) {
		t.Fatalf("revoked enable: %v", err)
	}
	if err := s.Trust(ctx, key, "Example publisher"); err != nil {
		t.Fatal(err)
	}
	aliases(t, s)
	if err := s.Apply(ctx, bundle, "enable"); err != nil {
		t.Fatal(err)
	}
	if err := s.Apply(ctx, bundle, "uninstall"); err != nil {
		t.Fatal(err)
	}
	aliases(t, s)
	if err := s.Apply(ctx, bundle, "forget"); err != nil {
		t.Fatal(err)
	}
	if got := readCatalog(t, s); len(got.Bundles) != 0 || len(got.Publishers) != 1 {
		t.Fatalf("unexpected catalog after removal: %+v", got)
	}
	if err := s.ForgetPublisher(ctx, publisher); !errors.Is(err, ErrConflict) {
		t.Fatalf("forgot trusted key: %v", err)
	}
	if err := s.Revoke(ctx, publisher); err != nil {
		t.Fatal(err)
	}
	if err := s.ForgetPublisher(ctx, publisher); err != nil {
		t.Fatal(err)
	}
	if got := readCatalog(t, s); len(got.Publishers) != 0 {
		t.Fatalf("revoked key retained: %+v", got.Publishers)
	}

}

func TestCatalogRejectsTamperingAndExtensionConflictsAtomically(t *testing.T) {
	s := openCatalog(t)
	key, p := signingKey(t)
	ctx := t.Context()
	for _, invalid := range []string{strings.Repeat("0", 64), "01" + strings.Repeat("0", 62)} {
		if err := s.Trust(ctx, invalid, "Invalid key"); !errors.Is(err, ErrInvalid) {
			t.Fatalf("low order key trusted: %v", err)
		}
	}
	if err := s.Trust(ctx, key, "Example publisher"); err != nil {
		t.Fatal(err)
	}
	m := fixtureManifest()
	valid := sign(t, key, p, m)
	broken := valid
	broken.Signature = strings.Repeat("0", 128)
	if err := s.Import(ctx, broken); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad signature: %v", err)
	}
	for _, ext := range []string{"md", "png", "html", "not.notes", "NEW"} {
		g := m
		g.Extensions = []string{ext}
		if err := s.Import(ctx, sign(t, key, p, g)); !errors.Is(err, ErrInvalid) {
			t.Fatalf("invalid extension %q accepted: %v", ext, err)
		}
	}
	if err := s.Import(ctx, valid); err != nil {
		t.Fatal(err)
	}
	m.Description = "Same version with replacement bytes"
	if err := s.Import(ctx, sign(t, key, p, m)); !errors.Is(err, ErrConflict) {
		t.Fatalf("replaced same version: %v", err)
	}
	id := readCatalog(t, s).Bundles[0].ID
	for _, act := range []string{"install", "enable"} {
		if err := s.Apply(ctx, id, act); err != nil {
			t.Fatal(err)
		}
	}
	m.Version = "1.1.0"
	if err := s.Import(ctx, sign(t, key, p, m)); err != nil {
		t.Fatal(err)
	}
	out := readCatalog(t, s)
	for _, b := range out.Bundles {
		if b.ID != id {
			if err := s.Apply(ctx, b.ID, "install"); !errors.Is(err, ErrConflict) {
				t.Fatalf("second installed version: %v", err)
			}
		}
	}

	otherKey, otherPriv := signingKey(t)
	if err := s.Trust(ctx, otherKey, "Second publisher"); err != nil {
		t.Fatal(err)
	}
	second := fixtureManifest()
	second.ID = "other"
	second.Extensions = []string{"unique", "notes"}
	if err := s.Import(ctx, sign(t, otherKey, otherPriv, second)); err != nil {
		t.Fatal(err)
	}
	secondID := ""
	for _, candidate := range readCatalog(t, s).Bundles {
		if candidate.Manifest.ID == "other" {
			secondID = candidate.ID
		}
	}
	if err := s.Apply(ctx, secondID, "install"); err != nil {
		t.Fatal(err)
	}
	if err := s.Apply(ctx, secondID, "enable"); !errors.Is(err, ErrConflict) {
		t.Fatalf("conflicting alias: %v", err)
	}
	aliases(t, s, "notes") // The alias before the conflict must roll back.
	if err := s.Apply(ctx, id, "disable"); err != nil {
		t.Fatal(err)
	}
	if err := s.Apply(ctx, secondID, "enable"); err != nil {
		t.Fatal(err)
	}
	aliases(t, s, "notes", "unique")
}

func TestVersionSwitchPreservesStateAndRollsBackConflictingAliases(t *testing.T) {
	s := openCatalog(t)
	ctx := t.Context()
	key, priv := signingKey(t)
	if err := s.Trust(ctx, key, "Example publisher"); err != nil {
		t.Fatal(err)
	}
	m := fixtureManifest()
	old := m
	m.Version, m.Extensions = "2.0.0", []string{"newnotes", "blocked"}
	block := fixtureManifest()
	block.ID, block.Extensions = "blocking", []string{"blocked"}
	ids := map[string]Bundle{}
	for _, item := range []Manifest{old, m, block} {
		if err := s.Import(ctx, sign(t, key, priv, item)); err != nil {
			t.Fatal(err)
		}
	}
	for _, item := range readCatalog(t, s).Bundles {
		ids[item.Manifest.ID+item.Manifest.Version] = item
	}
	first, target, blocker := ids["notes1.0.0"], ids["notes2.0.0"], ids["blocking1.0.0"]
	apply := func(id string, actions ...string) {
		t.Helper()
		for _, action := range actions {
			if err := s.Apply(ctx, id, action); err != nil {
				t.Fatal(err)
			}
		}
	}
	apply(first.ID, "install", "enable")
	apply(blocker.ID, "install", "enable")
	enabled := true
	review := VersionReview{CurrentID: first.ID, CurrentDigest: first.ManifestDigest, TargetDigest: target.ManifestDigest, Enabled: &enabled}
	if err := s.SwitchVersion(ctx, target.ID, review); !errors.Is(err, ErrConflict) {
		t.Fatalf("conflicting switch: %v", err)
	}
	aliases(t, s, "blocked", "notes")
	for _, item := range readCatalog(t, s).Bundles {
		if item.ID == first.ID && (!item.Installed || !item.Enabled) || item.ID == target.ID && (item.Installed || item.Enabled) {
			t.Fatalf("conflict changed the installed state: %+v", item)
		}
	}
	apply(blocker.ID, "disable")
	apply(first.ID, "disable")
	if err := s.SwitchVersion(ctx, target.ID, review); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale enabled switch: %v", err)
	}
	enabled = false
	apply(target.ID, "forget")
	m.Description = "Replacement with the same version number"
	if err := s.Import(ctx, sign(t, key, priv, m)); err != nil {
		t.Fatal(err)
	}
	if err := s.SwitchVersion(ctx, target.ID, review); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale manifest switch: %v", err)
	}
	for _, item := range readCatalog(t, s).Bundles {
		if item.ID == target.ID {
			review.TargetDigest = item.ManifestDigest
		}
	}
	if err := s.SwitchVersion(ctx, target.ID, review); err != nil {
		t.Fatal(err)
	}
	aliases(t, s)
	if err := s.Revoke(ctx, first.PublisherID); err != nil {
		t.Fatal(err)
	}
	rollback := VersionReview{CurrentID: target.ID, CurrentDigest: review.TargetDigest, TargetDigest: first.ManifestDigest, Enabled: &enabled}
	if err := s.SwitchVersion(ctx, first.ID, rollback); !errors.Is(err, ErrUntrusted) {
		t.Fatalf("revoked rollback: %v", err)
	}
}
