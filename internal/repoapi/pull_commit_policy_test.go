package repoapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/store"
)

func TestCommitPolicyRechecksLiveConfigurationAtAdmission(t *testing.T) {
	for _, test := range []struct {
		name        string
		observation verifiedPullCommitCount
		current     int64
		message     string
	}{
		{"disabled remains disabled", verifiedPullCommitCount{}, 0, ""},
		{"enabled since unverified observation", verifiedPullCommitCount{}, 1, "limit changed"},
		{"limit raised", verifiedPullCommitCount{true, 2}, 3, ""},
		{"limit lowered", verifiedPullCommitCount{true, 2}, 1, "source-only commits"},
		{"exact equality", verifiedPullCommitCount{true, 2}, 2, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := test.observation.permit(test.current)
			if test.message == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			var response *apiError
			if !errors.As(err, &response) || response.status != http.StatusConflict || !strings.Contains(response.Error(), test.message) {
				t.Fatalf("unexpected policy response: %v", err)
			}
		})
	}
}

// A native push may have updated the target since the branch list was read.
func TestPullCommitAdmissionUsesFreshNativeTips(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	id, _ := insertActiveRepository(t, db, seed, "private")
	loreID, freshTarget := strings.Repeat("c", 32), strings.Repeat("a", 64)
	if _, err := db.Exec("UPDATE repositories SET lore_repository_id=? WHERE id=?", loreID, id); err != nil {
		t.Fatal(err)
	}
	config, err := instanceconfig.Open(filepath.Join(t.TempDir(), "sourcelab.toml"), instanceconfig.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := config.Update(config.Snapshot().Revision, map[string]json.RawMessage{instanceconfig.PullMaxCommitsKey: json.RawMessage("1")}); err != nil {
		t.Fatal(err)
	}
	cli := &fakeCLI{run: func(_ context.Context, _ string, _ bool, args []string) (string, error) {
		cmd := strings.Join(args, " ")
		switch {
		case strings.HasSuffix(cmd, "branch list"):
			return pullFixtureEvents(), nil // deliberately preserves the old target
		case strings.HasSuffix(cmd, "branch info "+pullFeature):
			return fmt.Sprintf(`{"tagName":"branchInfo","data":{"id":%q,"name":"add-file","latestRemote":%q}}`, pullFeature, pullFeatureHash), nil
		case strings.HasSuffix(cmd, "branch info "+pullMain):
			return fmt.Sprintf(`{"tagName":"branchInfo","data":{"id":%q,"name":"main","latestRemote":%q}}`, pullMain, freshTarget), nil
		case strings.HasSuffix(cmd, "revision info "+pullFeatureHash):
			return fmt.Sprintf("{\"tagName\":\"revisionInfo\",\"data\":{\"repository\":%q,\"revision\":%q,\"parent\":[%q,%q]}}\n{\"tagName\":\"complete\",\"data\":{\"status\":0}}", loreID, pullFeatureHash, freshTarget, emptyCommitParent), nil
		case strings.HasSuffix(cmd, "revision info "+freshTarget):
			return fmt.Sprintf("{\"tagName\":\"revisionInfo\",\"data\":{\"repository\":%q,\"revision\":%q,\"parent\":[%q,%q]}}\n{\"tagName\":\"complete\",\"data\":{\"status\":0}}", loreID, freshTarget, pullMainHash, emptyCommitParent), nil
		default:
			return "", fmt.Errorf("unexpected native fixture call: %s", cmd)
		}
	}}
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, cli, Options{
		Root: t.TempDir(), RemoteBaseURL: "lore://127.0.0.1:41337", Configuration: config,
		Tokens: TokenProviderFunc(func(context.Context, string) (string, error) { return "fixture", nil }),
	})
	rec := request(t, mux, http.MethodPost, "/api/v1/repos/"+id+"/pulls", seed.OwnerID, map[string]string{
		"title": "Pin the fresh target", "source": pullFeature, "target": pullMain,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create with one source-only commit: %d %s", rec.Code, rec.Body)
	}
	var base, head string
	pull := decode[map[string]string](t, rec)["id"]
	if err := db.QueryRow("SELECT base_revision, head_revision FROM pull_requests WHERE id=?", pull).Scan(&base, &head); err != nil || base != freshTarget || head != pullFeatureHash {
		t.Fatalf("admitted incorrect revisions: %s %s: %v", base, head, err)
	}
}

func TestPullCommitLimitsTrackOwningTeamAndCurrentCeiling(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	id, _ := insertActiveRepository(t, db, seed, "private")
	config, err := instanceconfig.Open(filepath.Join(t.TempDir(), "sourcelab.toml"), instanceconfig.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := config.Update(config.Snapshot().Revision, map[string]json.RawMessage{instanceconfig.PullMaxCommitsKey: json.RawMessage("6")}); err != nil {
		t.Fatal(err)
	}
	orm, err := store.OpenGORMFromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{configuration: config}
	for _, v := range []struct{ team, repo, effective int64 }{
		{0, 0, 6}, {8, 9, 6}, {4, 7, 4}, {4, 3, 3}, {4, 0, 4}, {0, 0, 6},
	} {
		if _, err := db.Exec("UPDATE teams SET pull_max_commits=? WHERE id=?", v.team, seed.TeamNamespaceID); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec("UPDATE repositories SET pull_max_commits=? WHERE id=?", v.repo, id); err != nil {
			t.Fatal(err)
		}
		got, err := s.readPullCommitLimits(orm, id)
		want := pullCommitLimits{Instance: 6, Team: v.team, Repository: v.repo, Effective: v.effective}
		if err != nil || got != want {
			t.Fatalf("resolve Team %d and repository %d: got %+v, want %+v: %v", v.team, v.repo, got, want, err)
		}
		if err := s.admitPullCommitCount(orm, id, verifiedPullCommitCount{true, v.effective}); err != nil {
			t.Fatal(err)
		}
		if err := s.admitPullCommitCount(orm, id, verifiedPullCommitCount{true, v.effective + 1}); err == nil {
			t.Fatal("accepted a count over the live ceiling")
		}
	}
}
