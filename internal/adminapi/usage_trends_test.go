package adminapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/store"
)

func TestUsageTrendsRequireAdminAndDoNotExposeEntityMetadata(t *testing.T) {
	e := newTestEnv(t)
	admin := e.register("admin", "admin@example.test", "disposable-password")
	member := e.register("member", "member@example.test", "disposable-password")
	const route = "/api/v1/admin/usage-trends"
	assertStatus := func(rec *httptest.ResponseRecorder, want int) {
		t.Helper()
		if rec.Code != want || rec.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("unexpected response %d: %s", rec.Code, rec.Body)
		}
	}
	assertStatus(e.request(http.MethodGet, route, testClient{}, nil), http.StatusUnauthorized)
	assertStatus(e.request(http.MethodGet, route, member, nil), http.StatusForbidden)
	type history struct {
		Samples       []store.UsageTrendPoint
		RetentionDays int       `json:"retention_days"`
		ObservedAt    time.Time `json:"observed_at"`
	}
	empty := e.request(http.MethodGet, route, admin, nil)
	assertStatus(empty, http.StatusOK)
	if rows := decodeJSONBody[history](t, empty); rows.Samples == nil || len(rows.Samples) != 0 || rows.RetentionDays != 365 || rows.ObservedAt.IsZero() {
		t.Fatalf("no-data response: %+v", rows)
	}
	orm, err := store.OpenGORMFromDB(e.db)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Add(-time.Hour)
	if err := orm.Create(&store.AccessGroup{
		ID: "fixture-team-id", TeamID: "fixture-teamNamespace", NameKey: "private-name", Name: "private-name", Revision: "next-revision",
	}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Exec(`INSERT INTO repositories (id, project_id, storage_id, owner_id, slug, visibility, archived,
		lore_remote_name, provisioning_state, created_at) VALUES (?, ?, ?, ?, ?, 'private', TRUE, ?, 'active', ?)`,
		"fixture-repo", "fixture-project", "fixture-storage", member.UserID, "classified-repo", "member/classified-repo", now.Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	if err := store.CaptureUsageTrend(t.Context(), orm, now); err != nil {
		t.Fatal(err)
	}
	response := e.request(http.MethodGet, route, admin, nil)
	assertStatus(response, http.StatusOK)
	before := response.Body.String()
	for _, secret := range []string{"private-name", "classified-repo", "admin@example.test", member.UserID} {
		if strings.Contains(before, secret) {
			t.Fatal("history exposed entity metadata")
		}
	}
	got := decodeJSONBody[history](t, response)
	if len(got.Samples) != 1 || got.Samples[0].Users != 2 || got.Samples[0].Repositories != 1 || got.Samples[0].AccessGroups != 1 {
		t.Fatalf("incorrect totals: %+v", got)
	}
	if !got.ObservedAt.After(got.Samples[0].SampledAt) || got.ObservedAt.Location() != time.UTC || got.Samples[0].SampledAt.UnixMilli() != now.UnixMilli() {
		t.Fatalf("server check time and persisted observation must be distinct: %+v", got)
	}
}
