package adminapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Open-VCS/VersionLab/internal/authapi"
	"github.com/Open-VCS/VersionLab/internal/store"
)

func TestAnnouncementScheduleAudienceAndAdministration(t *testing.T) {
	env := newTestEnv(t)
	admin := env.register("operator", "operator@example.test", "valid-fixture-test-password")
	member := env.register("member", "member@example.test", "valid-fixture-test-password")
	assertStatus := func(rec *httptest.ResponseRecorder, want int) {
		t.Helper()
		if rec.Code != want {
			t.Fatalf("got %d want %d: %s", rec.Code, want, rec.Body)
		}
		if got := rec.Header().Get("Cache-Control"); got != "private, no-store" {
			t.Fatalf("announcement cache policy: %q", got)
		}
	}
	now := time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)
	orm, err := store.OpenGORMFromDB(env.db)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	s := server{orm: orm, now: func() time.Time { return now }, userID: func(r *http.Request) (string, error) {
		return authapi.UserID(r, env.db)
	}}
	s.registerAnnouncements(mux)
	env.mux = mux

	draft := announcementDraft{Title: "Public information", Message: "Plain <script> text\nnot HTML", Audience: "public", Severity: "info", Dismissible: true}
	assertStatus(env.request("GET", adminAnnouncements, testClient{}, nil), 401)
	assertStatus(env.request("POST", adminAnnouncements, member, draft), 403)
	assertStatus(env.request("GET", adminAnnouncements, member, nil), 403)
	crossOrigin := httptest.NewRequest("POST", adminAnnouncements, nil)
	crossOrigin.AddCookie(&http.Cookie{Name: sessionCookie, Value: admin.Session})
	crossOrigin.Header.Set("X-CSRF-Token", admin.CSRF)
	crossOrigin.Header.Set("Origin", "https://example.invalid")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, crossOrigin)
	assertStatus(rec, 403)
	unverified := admin
	unverified.CSRF = ""
	assertStatus(env.request("POST", adminAnnouncements, unverified, draft), 403)

	create := func(input announcementDraft) announcementView {
		t.Helper()
		rec := env.request("POST", adminAnnouncements, admin, input)
		assertStatus(rec, 201)
		return decodeJSONBody[announcementView](t, rec)
	}
	public := create(draft)
	begins, ends := now.Add(time.Second), now.Add(2*time.Second)
	members := create(announcementDraft{Title: "Members only", Message: "Confidential", Audience: "signed_in", Severity: "critical", StartsAt: &begins, EndsAt: &ends})
	visible := func(user testClient) []announcementView {
		rec := env.request("GET", visibleAnnouncements, user, nil)
		assertStatus(rec, 200)
		if rec.Header().Get("Vary") != "Cookie" {
			t.Fatal("signed-in response does not vary by cookie")
		}
		return decodeJSONBody[[]announcementView](t, rec)
	}
	if before := visible(member); len(before) != 1 || before[0].ID != public.ID || before[0].Message != draft.Message {
		t.Fatalf("before activation: %+v", before)
	}
	now = begins
	if active := visible(member); len(active) != 2 || active[0].ID != members.ID {
		t.Fatalf("at inclusive start: %+v", active)
	}
	if active := visible(testClient{}); len(active) != 1 || active[0].ID != public.ID {
		t.Fatalf("anonymous response contained member content: %+v", active)
	}
	if _, err := env.db.Exec("UPDATE users SET suspended = TRUE WHERE id = ?", member.UserID); err != nil {
		t.Fatal(err)
	}
	if active := visible(member); len(active) != 1 || active[0].ID != public.ID {
		t.Fatalf("suspended user response contained member content: %+v", active)
	}
	now = ends
	if active := visible(admin); len(active) != 1 || active[0].ID != public.ID {
		t.Fatalf("at exclusive end: %+v", active)
	}
	adminList := env.request("GET", adminAnnouncements, admin, nil)
	assertStatus(adminList, 200)
	if list := decodeJSONBody[struct{ Items []announcementView }](t, adminList); len(list.Items) != 2 {
		t.Fatalf("admin history: %+v", list)
	}

	path := adminAnnouncements + "/" + public.ID
	draft.Revision = public.Revision
	draft.Message = "Updated"
	draft.Dismissible = false
	draft.StartsAt = &public.StartsAt
	draft.EndsAt = &ends
	// The end can be in the past for historical records; only ordering matters.
	rec = env.request("PUT", path, admin, draft)
	assertStatus(rec, 200)
	after := decodeJSONBody[announcementView](t, rec)
	if after.Revision == public.Revision || after.Dismissible || after.Message != "Updated" {
		t.Fatalf("update not applied: %+v", after)
	}
	assertStatus(env.request("PUT", path, admin, draft), 409)
	draft.Revision = after.Revision
	draft.EndsAt = nil
	draft.Audience = "anything"
	assertStatus(env.request("PUT", path, admin, draft), 422)
	draft.Audience = "public"
	draft.EndsAt = &public.StartsAt
	assertStatus(env.request("PUT", path, admin, draft), 422)

	remove := func(revision string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("DELETE", path, nil)
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: admin.Session})
		req.Header.Set("Origin", testOrigin)
		req.Header.Set("X-CSRF-Token", admin.CSRF)
		req.Header.Set("If-Match", `"`+revision+`"`)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	assertStatus(remove(public.Revision), 409)
	assertStatus(remove(after.Revision), 204)
	if rows := env.count("SELECT COUNT(*) FROM instance_announcements"); rows != 1 {
		t.Fatalf("delete left %d announcement rows", rows)
	}
}
