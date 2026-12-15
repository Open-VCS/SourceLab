package adminapi

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/accountnamespace"
	"github.com/Open-VCS/SourceLab/internal/authapi"
	"github.com/Open-VCS/SourceLab/internal/instanceusage"
)

func TestAdminResourceStatsReadOnlySample(t *testing.T) {
	env := newTestEnv(t)
	admin := env.register("admin-one", "admin@example.test", "password-admin")
	member := env.register("member-one", "member@example.test", "password-member")
	env.mux = http.NewServeMux()
	stamp := time.Now().UTC().Add(-30 * time.Second)
	reads := 0
	Register(env.mux, env.db, func(r *http.Request) (string, error) {
		return authapi.UserID(r, env.db)
	}, Options{
		ResourceUsage: func() instanceusage.Snapshot {
			reads++
			return instanceusage.Snapshot{SampledAt: stamp, Scope: "sourcelab_process"}
		},
		LoreStatus: func(context.Context) LoreStatus {
			t.Fatal("resource polling queried Lore health")
			return LoreStatus{}
		},
	})
	const path = "/api/v1/admin/stats/resources"
	for _, check := range []struct {
		client testClient
		status int
	}{{testClient{}, http.StatusUnauthorized}, {member, http.StatusForbidden}} {
		rec := env.request(http.MethodGet, path, check.client, nil)
		if rec.Code != check.status || rec.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("resource polling access = %d, cache = %q", rec.Code, rec.Header().Get("Cache-Control"))
		}
	}
	if reads != 0 {
		t.Fatal("read resource usage for a non-administrator")
	}
	// A full stats read needs the issues table. Resource polling never does.
	if _, err := env.db.Exec("DROP TABLE issues"); err != nil {
		t.Fatal(err)
	}
	rec := env.request(http.MethodGet, path, admin, nil)
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("resource polling = %d, cache = %q, %s", rec.Code, rec.Header().Get("Cache-Control"), rec.Body.String())
	}
	data := decodeJSONBody[struct {
		ResourceUsage instanceusage.Snapshot `json:"resource_usage"`
		ObservedAt    time.Time              `json:"observed_at"`
	}](t, rec)
	if reads != 1 || !data.ObservedAt.After(stamp) || !data.ResourceUsage.SampledAt.Equal(stamp) || data.ResourceUsage.Scope != "sourcelab_process" {
		t.Fatalf("unexpected resource data: %+v (reads=%d)", data, reads)
	}
}

func TestAdminStatsTeamCountDoesNotCountPersonalNamespaces(t *testing.T) {
	env := newTestEnv(t)
	admin := env.register("admin-one", "admin@example.test", "password-admin")
	member := env.register("member-one", "member@example.test", "password-member")
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := env.db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	stamp := time.Now().UTC().Format(time.RFC3339Nano)
	// Compare one generated personal namespace beside two actual teams, one
	// of which simply happens to use the same slug prefix. Explicit access
	// groups have their own legacy count and must not inflate Team totals.
	exec("INSERT INTO teams(id,slug,name,created_at) VALUES('personal',?,'Personal',?),('studio','studio','Studio',?),('platform','default-platform','Platform',?)",
		accountnamespace.DefaultNamespaceSlug(member.UserID), stamp, stamp, stamp)
	exec("INSERT INTO memberships(id,team_id,user_id,role,created_at) VALUES('personal-owner','personal',?,'owner',?)", member.UserID, stamp)
	exec("INSERT INTO access_groups(id,team_id,name,name_key,revision) VALUES('group1','studio','Engine','engine','v1'),('group2','studio','Art','art','v1'),('group3','platform','CI','ci','v1')")
	rec := env.request(http.MethodGet, "/api/v1/admin/stats", admin, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("stats = %d: %s", rec.Code, rec.Body.String())
	}
	stats := decodeJSONBody[statsResponse](t, rec)
	if stats.Teams != 2 || stats.AccessGroups != 3 {
		t.Fatalf("counts = %d teams, %d access groups", stats.Teams, stats.AccessGroups)
	}
}
