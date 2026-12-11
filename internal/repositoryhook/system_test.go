package repositoryhook

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestSystemHookSignedDeliveryAndRevocation(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "system-hooks.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&Endpoint{}, &Delivery{}, &BranchSubscription{}); err != nil {
		t.Fatal(err)
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if err := db.Exec(query, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	exec("CREATE TABLE repositories (id TEXT PRIMARY KEY, visibility TEXT, archived BOOLEAN, provisioning_state TEXT)")
	exec("INSERT INTO repositories VALUES ('public', 'public', FALSE, 'active'), ('private', 'private', FALSE, 'active')")
	exec("CREATE TABLE users (id TEXT PRIMARY KEY, is_admin BOOLEAN, suspended BOOLEAN)")
	exec("INSERT INTO users VALUES ('admin', TRUE, FALSE), ('member', FALSE, FALSE)")
	svc := New(db, []byte(strings.Repeat("m", 32)))
	secret := strings.Repeat("s", 48)
	e, err := svc.CreateSystem(db, "admin", "https://receiver.example.test/hooks", secret)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateSystem(db, "member", "https://receiver.example.test/hooks", secret); err != ErrSystemOwner {
		t.Fatalf("ordinary account can create system hook: %v", err)
	}
	release := &Release{ID: "release", Version: "v1.2", Revision: strings.Repeat("a", 64), BranchID: strings.Repeat("b", 32)}
	observed := make(chan Payload, 8)
	receiver := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		h := hmac.New(sha256.New, []byte(secret))
		h.Write([]byte(r.Header.Get("X-SourceLab-Timestamp") + "." + r.Header.Get("X-SourceLab-Delivery") + "." + string(raw)))
		var payload Payload
		if err != nil || json.Unmarshal(raw, &payload) != nil || r.Method != http.MethodPost || r.URL.Path != "/hooks" ||
			r.Header.Get("X-SourceLab-Signature") != "sha256="+hex.EncodeToString(h.Sum(nil)) ||
			r.Header.Get("X-SourceLab-Delivery") != payload.DeliveryID || r.Header.Get("X-SourceLab-Event") != payload.Event {
			t.Error("webhook signature, payload or headers do not match")
		}
		observed <- payload
		w.WriteHeader(http.StatusNoContent)
	}))
	defer receiver.Close()
	target, err := url.Parse(receiver.URL)
	if err != nil {
		t.Fatal(err)
	}
	svc.post = postWithTransport(fixtureTransport(func(r *http.Request) (*http.Response, error) {
		r = r.Clone(r.Context())
		r.URL.Scheme, r.URL.Host = target.Scheme, target.Host
		return receiver.Client().Transport.RoundTrip(r)
	}))
	enqueue := func(repo string) {
		t.Helper()
		if err := svc.EnqueueSystemRelease(db, Payload{Event: ReleasePublished, RepositoryID: repo, RepositorySlug: repo,
			OrganisationID: "should-not-be-forwarded", Release: release}); err != nil {
			t.Fatal(err)
		}
	}
	send := func(want bool) {
		t.Helper()
		worked, err := svc.once(t.Context())
		if err != nil || worked != want {
			t.Fatalf("dispatch got %v, want %v: %v", worked, want, err)
		}
	}
	enqueue("private")
	send(false)
	enqueue("public")
	send(true)
	select {
	case got := <-observed:
		if got.Release == nil || *got.Release != *release || got.RepositoryID != "public" || got.OrganisationID != "" {
			t.Fatalf("unexpected release delivery: %+v", got)
		}
	default:
		t.Fatal("no signed release delivery")
	}
	enqueue("public")
	exec("UPDATE repositories SET visibility='private' WHERE id='public'")
	send(true)
	exec("UPDATE repositories SET visibility='public' WHERE id='public'")
	enqueue("public")
	exec("UPDATE users SET suspended=TRUE WHERE id='admin'")
	send(true)
	select {
	case got := <-observed:
		t.Fatalf("revalidation allowed out-of-scope delivery: %+v", got)
	default:
	}
	eps, err := svc.SystemEndpoints(t.Context())
	if err != nil || len(eps) != 1 || !eps[0].Paused {
		t.Fatalf("paused endpoint: %+v, %v", eps, err)
	}
	exec("UPDATE users SET suspended=FALSE WHERE id='admin'")
	if err := svc.EnqueueSystemPing(db, e); err != nil {
		t.Fatal(err)
	}
	send(true)
	select {
	case got := <-observed:
		if got.Event != Ping || got.RepositoryID != "" || got.Release != nil {
			t.Fatalf("ping included repository data: %+v", got)
		}
	default:
		t.Fatal("no signed ping delivery")
	}
}
