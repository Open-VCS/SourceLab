package repoapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/projectapi"
)

func TestWebMergeChecksNativeEvidence(t *testing.T) {
	id := strings.Repeat("a", 32)
	pull := mergePullRecord{
		SourceBranchID: strings.Repeat("b", 32), TargetBranchID: strings.Repeat("c", 32),
		BaseRevision: strings.Repeat("d", 64), HeadRevision: strings.Repeat("e", 64),
	}
	candidate := strings.Repeat("f", 64)
	event := func(tag string, data map[string]any) loreEvent {
		t.Helper()
		raw, err := json.Marshal(data)
		if err != nil {
			t.Fatal(err)
		}
		return loreEvent{TagName: tag, Data: raw}
	}
	start := event("branchMergeStartBegin", map[string]any{"branch": pull.SourceBranchID, "revision": pull.HeadRevision})
	end := event("branchMergeStartEnd", map[string]any{"hasConflicts": 0})
	commit := func(parent string) loreEvent {
		return event("revisionCommitRevision", map[string]any{
			"repository": id, "branch": pull.TargetBranchID, "revision": candidate, "parent": pull.BaseRevision, "parentOther": parent,
		})
	}
	verified, err := verifyMergeCandidate([]loreEvent{start, end, commit(pull.HeadRevision)}, &repository{LoreRepositoryID: &id}, pull)
	if err != nil || verified != candidate {
		t.Fatalf("valid candidate=%q (%v)", verified, err)
	}
	for _, trace := range [][]loreEvent{
		{start, end, commit(strings.Repeat("1", 64))},
		{start, event("branchMergeStartEnd", map[string]any{"hasConflicts": 1}), commit(pull.HeadRevision)},
		{start, end, commit(pull.HeadRevision), commit(pull.HeadRevision)},
		{start, commit(pull.HeadRevision)},
	} {
		if _, err := verifyMergeCandidate(trace, &repository{LoreRepositoryID: &id}, pull); err == nil {
			t.Fatal("accepted insufficient or conflicting native evidence")
		}
	}
}

func TestDecodeExpectedMergeHead(t *testing.T) {
	hash := strings.Repeat("b", 64)
	for _, test := range []struct {
		input, pin string
		valid      bool
	}{
		{"", "", true}, {"{}", "", true}, {`{"head_revision":"` + hash + `"}`, hash, true},
		{`{"head_revision":""}`, "", false}, {`{"head_revision":"bad"}`, "", false},
		{`{"head_revision":null}`, "", false}, {`{"head_revision":42}`, "", false},
		{`{"base_revision":"` + hash + `"}`, "", false}, {`{}{}`, "", false},
		{`null`, "", false}, {`[]`, "", false},
	} {
		pin, err := decodeExpectedMergeHead(strings.NewReader(test.input))
		if pin != test.pin || (err == nil) != test.valid {
			t.Fatalf("decode %q got %q / %v", test.input, pin, err)
		}
	}
}

func TestDecodeMergeRequestOptions(t *testing.T) {
	hash := strings.Repeat("b", 64)
	for _, test := range []struct {
		input  string
		head   string
		remove bool
		valid  bool
	}{
		{`{"delete_source_branch":true}`, "", true, true},
		{`{"head_revision":"` + hash + `","delete_source_branch":true}`, hash, true, true},
		{`{"head_revision":"` + hash + `","delete_source_branch":false}`, hash, false, true},
		{`{"delete_source_branch":null}`, "", false, false},
		{`{"delete_source_branch":"true"}`, "", false, false},
		{`{"delete_source_branch":1}`, "", false, false},
		{`{"head_revision":"` + hash + `","delete_source_branch":null}`, "", false, false},
		{`{"head_revision":"` + hash + `","delete_source_branch":true,"extra":1}`, "", false, false},
		{`{"unknown":true}`, "", false, false},
	} {
		options, err := decodeMergeRequest(strings.NewReader(test.input))
		if (err == nil) != test.valid || options.HeadRevision != test.head || options.DeleteSourceBranch != test.remove {
			t.Fatalf("decode %q got %+v / %v", test.input, options, err)
		}
	}
}

func TestRequireMergeHeadRevisionLiveAPI(t *testing.T) {
	t.Setenv("SOURCELAB_REQUIRE_MERGE_HEAD_REVISION", "")
	db := newPullSettingsDB(t)
	seed := seedBase(t, db)
	repo, _ := insertActiveRepository(t, db, seed, "private")
	base, head := strings.Repeat("a", 64), strings.Repeat("b", 64)
	id := seedChecklistPull(t, db, seed.OwnerID, repo, base, head, strings.Repeat("c", 32), strings.Repeat("d", 32))
	if _, err := db.Exec("UPDATE pull_requests SET draft=TRUE WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	cfg, err := instanceconfig.Open(filepath.Join(t.TempDir(), "sourcelab.toml"), instanceconfig.Options{})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	projectapi.Register(mux, db, testUserID, cfg)
	RegisterWithOptions(mux, db, testUserID, nil, Options{Root: t.TempDir(), Configuration: cfg})
	path := "/api/v1/repos/" + repo + "/pulls/" + id + "/merge"
	assert := func(user string, body any, status int, message string) {
		t.Helper()
		rec := request(t, mux, http.MethodPost, path, user, body)
		if rec.Code != status || !strings.Contains(rec.Body.String(), message) {
			t.Fatalf("want %d %q, got %d %s", status, message, rec.Code, rec.Body)
		}
	}
	teamPath := "/api/v1/teams/" + seed.TeamNamespaceID + "/merge-governance"
	settingsPath := "/api/v1/repos/" + repo + "/pull-settings"
	set := func(method, path, actor string, enabled bool, want int) *httptest.ResponseRecorder {
		t.Helper()
		rec := request(t, mux, method, path, actor, map[string]bool{"require_merge_head_revision": enabled})
		if rec.Code != want {
			t.Fatalf("%s %s: got %d want %d: %s", method, path, rec.Code, want, rec.Body)
		}
		return rec
	}
	assert(seed.OwnerID, nil, http.StatusConflict, "Mark this draft")
	set(http.MethodPut, teamPath, seed.OutsiderID, true, http.StatusForbidden)
	set(http.MethodPut, teamPath, seed.OwnerID, true, http.StatusOK)
	assert(seed.OwnerID, nil, http.StatusPreconditionRequired, "this team requires head_revision")
	rec := set(http.MethodPatch, settingsPath, seed.OwnerID, false, http.StatusOK)
	if settings := decode[pullSettings](t, rec); settings.RequireMergeHeadRevision ||
		settings.MergeHeadRevisionPolicy == nil || *settings.MergeHeadRevisionPolicy != (mergeRequirementPolicy{TeamNamespace: true, Effective: true}) {
		t.Fatalf("unexpected inherited policy: %+v", settings.MergeHeadRevisionPolicy)
	}
	set(http.MethodPatch, settingsPath, seed.OwnerID, true, http.StatusOK)
	set(http.MethodPut, teamPath, seed.OwnerID, false, http.StatusOK)
	assert(seed.OwnerID, nil, http.StatusPreconditionRequired, "this repository requires head_revision")
	set(http.MethodPatch, settingsPath, seed.OwnerID, false, http.StatusOK)
	assert(seed.OwnerID, nil, http.StatusConflict, "Mark this draft")
	assert(seed.OwnerID, map[string]string{"head_revision": base}, http.StatusConflict, "reviewed source revision changed")
	assert(seed.OwnerID, map[string]string{"head_revision": "not-a-revision"}, http.StatusBadRequest, "full 64-character")
	if _, err := cfg.Update(cfg.Snapshot().Revision, map[string]json.RawMessage{instanceconfig.RequireMergeHeadRevisionKey: json.RawMessage("true")}); err != nil {
		t.Fatal(err)
	}
	assert("", nil, http.StatusUnauthorized, "")
	assert(seed.OutsiderID, nil, http.StatusNotFound, "")
	assert(seed.OwnerID, nil, http.StatusPreconditionRequired, "this instance requires head_revision")
	assert(seed.OwnerID, map[string]string{"head_revision": strings.ToUpper(head)}, http.StatusConflict, "Mark this draft")
	if _, err := cfg.Update(cfg.Snapshot().Revision, map[string]json.RawMessage{instanceconfig.RequireMergeHeadRevisionKey: json.RawMessage("false")}); err != nil {
		t.Fatal(err)
	}
	assert(seed.OwnerID, nil, http.StatusConflict, "Mark this draft")
}
