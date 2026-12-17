package repoapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/overviewtraffic"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/google/uuid"
)

func TestOverviewTrafficUsesOnlyAuthorizedCompletedRootResponses(t *testing.T) {
	db := newUsageTestDB(t)
	seed := seedBase(t, db)
	pub, _ := insertRepositoryWithSlug(t, db, seed, "selected-public", "public")
	private, _ := insertRepositoryWithSlug(t, db, seed, "selected-private", "private")
	other, _ := insertRepositoryWithSlug(t, db, seed, "not-selected", "public")
	orm, err := store.OpenGORMFromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	record := overviewtraffic.New([]string{pub, private}, false)
	var failRead bool
	lore := &fakeCLI{run: func(_ context.Context, _ string, _ bool, args []string) (string, error) {
		if failRead {
			return "", errors.New("fixture tree unavailable")
		}
		if !strings.Contains(strings.Join(args, " "), "repository dump") {
			t.Fatalf("unexpected extra Lore request: %v", args)
		}
		return usageDump(usageRevision), nil
	}}
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, lore, Options{Root: t.TempDir(), OverviewTraffic: record})
	tree := func(method, id, suffix, user string, mark bool, w http.ResponseWriter) {
		t.Helper()
		r := httptest.NewRequest(method, "/api/v1/repos/"+id+"/tree"+suffix, nil)
		r.Header.Set("X-Test-User", user)
		if mark {
			r.Header.Set("X-SourceLab-Web-Overview", "1")
		}
		mux.ServeHTTP(w, r)
	}
	expect := func(method, id, suffix, user string, mark bool, want int) {
		t.Helper()
		w := httptest.NewRecorder()
		tree(method, id, suffix, user, mark, w)
		if w.Code != want {
			t.Fatalf("%s %s %s returned %d, expected %d: %s", method, id, suffix, w.Code, want, w.Body.String())
		}
	}
	expect(http.MethodGet, pub, "", "", true, http.StatusOK)
	expect(http.MethodGet, private, "", seed.OwnerID, true, http.StatusOK)
	expect(http.MethodGet, private, "", seed.OutsiderID, true, http.StatusNotFound)
	expect(http.MethodGet, uuid.NewString(), "", "", true, http.StatusNotFound)
	expect(http.MethodGet, other, "", "", true, http.StatusOK)
	expect(http.MethodGet, pub, "", "", false, http.StatusOK)
	expect(http.MethodGet, pub, "?path=Content", "", true, http.StatusOK)
	expect(http.MethodHead, pub, "", "", true, http.StatusOK)
	tree(http.MethodGet, pub, "", "", true, disconnectedOverviewWriter{httptest.NewRecorder()})
	failRead = true
	failure := httptest.NewRecorder()
	tree(http.MethodGet, pub, "", "", true, failure)
	if failure.Code < 400 {
		t.Fatalf("expected failed tree, got %d", failure.Code)
	}

	var rows int64
	if err := orm.Model(&overviewtraffic.Daily{}).Count(&rows).Error; err != nil || rows != 0 {
		t.Fatalf("public request wrote SQL before flush: %d %v", rows, err)
	}
	if err := record.Flush(t.Context(), orm, time.Now()); err != nil {
		t.Fatal(err)
	}
	read := func(id, actor string, want int) *httptest.ResponseRecorder {
		t.Helper()
		got := request(t, mux, http.MethodGet, "/api/v1/repos/"+id+"/overview-traffic", actor, nil)
		if got.Code != want || got.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("traffic GET returned %d want %d: %s %v", got.Code, want, got.Body, got.Header())
		}
		return got
	}
	for _, id := range []string{pub, private} {
		report := decode[overviewTrafficResponse](t, read(id, seed.OwnerID, http.StatusOK))
		if !report.Selected || !report.Recording || len(report.Days) != 1 || report.Days[0].Reads != 1 {
			t.Fatalf("traffic report %s: %+v", id, report)
		}
	}
	read(pub, "", http.StatusUnauthorized)
	read(pub, seed.OutsiderID, http.StatusForbidden)
	read(private, seed.OutsiderID, http.StatusNotFound)
	report := decode[overviewTrafficResponse](t, read(other, seed.OwnerID, http.StatusOK))
	if report.Selected || report.Recording || len(report.Days) != 0 {
		t.Fatalf("unselected repository recorded traffic: %+v", report)
	}
}

type disconnectedOverviewWriter struct{ *httptest.ResponseRecorder }

func (disconnectedOverviewWriter) Write([]byte) (int, error) {
	return 0, errors.New("fixture response disconnected")
}

func TestOverviewTrafficBoundsRetentionWritersAndConfigChurn(t *testing.T) {
	db := newUsageTestDB(t)
	seed := seedBase(t, db)
	orm, err := store.OpenGORMFromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 17, 17, 0, 0, 0, time.UTC)
	ids := make([]string, 0, overviewtraffic.MaxRepositories)
	for range overviewtraffic.MaxRepositories {
		repo, _ := insertActiveRepository(t, db, seed, "public")
		ids = append(ids, repo)
	}
	first := overviewtraffic.New(ids, false)
	second := overviewtraffic.New(ids, false)
	for offset := -overviewtraffic.Days; offset <= 0; offset++ {
		when := now.AddDate(0, 0, offset)
		for _, id := range ids {
			first.Record(id, when)
		}
		if err := first.Flush(t.Context(), orm, when); err != nil {
			t.Fatal(err)
		}
	}
	var rows int64
	if err := orm.Model(&overviewtraffic.Daily{}).Count(&rows).Error; err != nil || rows != overviewtraffic.MaxRepositories*overviewtraffic.Days {
		t.Fatalf("daily retention: %d %v", rows, err)
	}
	var group sync.WaitGroup
	for range 64 {
		group.Go(func() { first.Record(ids[0], now); second.Record(ids[0], now) })
	}
	group.Wait()
	for _, recorder := range []*overviewtraffic.Recorder{first, second} {
		if err := recorder.Flush(t.Context(), orm, now); err != nil {
			t.Fatal(err)
		}
	}
	var current overviewtraffic.Daily
	if err := orm.Where("repository_id=? AND day_utc=?", ids[0], overviewtraffic.UTCDay(now)).Take(&current).Error; err != nil || current.ReadCount != 129 {
		t.Fatalf("independent recorder increments were lost: %+v %v", current, err)
	}
	// A failed flush is not retried after an uncertain commit. Verify that
	// the next successful worker pass does not duplicate the lost batch.
	first.Record(ids[0], now)
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if err := first.Flush(cancelled, orm, now); err == nil {
		t.Fatal("cancelled traffic flush unexpectedly succeeded")
	}
	if err := first.Flush(t.Context(), orm, now); err != nil {
		t.Fatal(err)
	}
	if err := orm.Where("repository_id=? AND day_utc=?", ids[0], overviewtraffic.UTCDay(now)).Take(&current).Error; err != nil || current.ReadCount != 129 {
		t.Fatalf("failed batch was replayed: %+v %v", current, err)
	}
	paused := overviewtraffic.New(ids, true)
	paused.Record(ids[0], now)
	if err := paused.Flush(t.Context(), orm, now); err != nil || paused.Recording(ids[0]) {
		t.Fatalf("read-only collector: %v", err)
	}
	deselected := overviewtraffic.New(ids[1:2], false)
	if err := deselected.Flush(t.Context(), orm, now); err != nil {
		t.Fatal(err)
	}
	if err := orm.Model(&overviewtraffic.Daily{}).Count(&rows).Error; err != nil || rows != overviewtraffic.Days {
		t.Fatalf("allowlist churn retained removed repositories: %d %v", rows, err)
	}
	off := overviewtraffic.New(nil, false)
	off.Record(ids[1], now)
	if err := off.Flush(t.Context(), orm, now); err != nil {
		t.Fatal(err)
	}
	if err := orm.Model(&overviewtraffic.Daily{}).Count(&rows).Error; err != nil || rows != 0 {
		t.Fatalf("disabled collector left recorded data: %d %v", rows, err)
	}
	if overviewtraffic.ValidateRepositories(append(ids, uuid.NewString())) == nil ||
		overviewtraffic.ValidateRepositories([]string{ids[0], ids[0]}) == nil ||
		overviewtraffic.ValidateRepositories([]string{"name/slug"}) == nil {
		t.Fatal("invalid allowlist accepted")
	}
}
