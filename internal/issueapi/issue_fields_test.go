package issueapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	slstore "github.com/Open-VCS/SourceLab/internal/store"
	"github.com/google/uuid"
)

func TestIssueFieldsValuesTypesRevisionsAndRetirement(t *testing.T) {
	s, seed := newIssueTestStore(t)
	const owner = "repo-owner-1"
	ctx := t.Context()
	first, err := s.createIssue(ctx, seed.repository, owner, "Existing issue", "body", issueCreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.createIssue(ctx, seed.repository, owner, "Another issue", "body", issueCreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	Register(mux, s.db, func(r *http.Request) (string, error) { return r.Header.Get("X-Test-Actor"), nil })
	base := "/api/v1/repos/" + seed.repository
	issues := base + "/issues/"
	definitions := base + "/issue-fields"
	values := issues + first.ID + "/fields"
	call := func(method, path string, body any, status int) []byte {
		t.Helper()
		return fieldRequest(t, mux, method, path, owner, body, status)
	}
	start := fieldDecode[issueFieldValuesView](t, call("GET", values, nil, 200))
	if !start.CanEdit || start.Fields == nil || len(start.Fields) != 0 {
		t.Fatalf("unknown fields must begin empty for an existing issue: %+v", start)
	}
	fields := map[string]issueFieldDefinitionView{}
	for _, kind := range []string{fieldText, fieldInteger, fieldBoolean, fieldDate, fieldSelect} {
		input := issueFieldDefinitionInput{Name: "Example " + kind, Kind: kind}
		if kind == fieldSelect {
			input.Choices = []issueFieldChoiceInput{{Label: "Windows"}, {Label: "Linux"}}
		}
		saved := fieldDecode[issueFieldDefinitionView](t, call("POST", definitions, input, 201))
		if !validUUID(saved.ID) || saved.Revision != 1 || saved.Kind != kind {
			t.Fatalf("invalid new definition: %+v", saved)
		}
		fields[kind] = saved
	}
	update := func(field issueFieldDefinitionView, rev int64, value any) map[string]any {
		return map[string]any{"definition_revision": field.Revision, "revision": rev, "value": value}
	}
	for _, field := range fieldDecode[issueFieldValuesView](t, call("GET", values, nil, 200)).Fields {
		if field.Revision != 0 || field.Value != nil {
			t.Fatalf("new optional field not unset: %+v", field)
		}
	}
	expected := map[string]any{
		fieldText: "Renderer preview", fieldInteger: float64(0), fieldBoolean: false, fieldDate: "2028-02-29",
		fieldSelect: fields[fieldSelect].Choices[0].ID,
	}
	for kind, value := range expected {
		field := fields[kind]
		got := fieldDecode[issueFieldValueView](t, call("PUT", values+"/"+field.ID, update(field, 0, value), 200))
		if got.Value != value || got.Revision != 1 {
			t.Fatalf("%s persisted wrong typed value or first revision: %+v", kind, got)
		}
	}
	for kind, value := range map[string]any{
		fieldText: "multi\nline", fieldInteger: 1_000_000_001, fieldBoolean: "true", fieldDate: "2027-02-29", fieldSelect: uuid.NewString(),
	} {
		call("PUT", values+"/"+fields[kind].ID, update(fields[kind], 1, value), 422)
	}
	got := fieldDecode[issueFieldValuesView](t, call("GET", values, nil, 200))
	for _, entry := range got.Fields {
		if entry.Revision != 1 || entry.Value != expected[entry.Definition.Kind] {
			t.Fatalf("a rejected value changed durable data: %+v", entry)
		}
	}
	integer := fields[fieldInteger]
	cleared := fieldDecode[issueFieldValueView](t, call("PUT", values+"/"+integer.ID, update(integer, 1, nil), 200))
	if cleared.Value != nil || cleared.Revision != 2 {
		t.Fatalf("clear didn't preserve revision: %+v", cleared)
	}
	call("PUT", values+"/"+integer.ID, update(integer, 0, 9), 409)

	selectField := fields[fieldSelect]
	windows, linux := selectField.Choices[0], selectField.Choices[1]
	archive := true
	notArchived := false
	in := issueFieldDefinitionInput{
		Name: "Target platform", Revision: 1, Archived: &notArchived,
		Choices: []issueFieldChoiceInput{{ID: windows.ID, Label: windows.Label, Archived: true}, {ID: linux.ID, Label: "Linux build"}},
	}
	call("PUT", definitions+"/"+selectField.ID, issueFieldDefinitionInput{
		Name: in.Name, Revision: 1, Archived: &notArchived, Choices: in.Choices[1:],
	}, 422)
	changed := fieldDecode[issueFieldDefinitionView](t, call("PUT", definitions+"/"+selectField.ID, in, 200))
	if changed.Revision != 2 || changed.Choices[0].ID != windows.ID || changed.Choices[1].ID != linux.ID || !changed.Choices[0].Archived {
		t.Fatalf("choices/revision not stable: %+v", changed)
	}
	call("PUT", definitions+"/"+selectField.ID, in, 409)
	call("PUT", values+"/"+changed.ID, update(selectField, 1, linux.ID), 409)
	call("PUT", values+"/"+changed.ID, update(changed, 1, windows.ID), 422)
	for _, entry := range fieldDecode[issueFieldValuesView](t, call("GET", values, nil, 200)).Fields {
		if entry.Definition.ID == changed.ID && (entry.Value != windows.ID || entry.Definition.Choices[0].Label != windows.Label) {
			t.Fatalf("archived choice lost its earlier value or label: %+v", entry)
		}
	}
	in.Archived, in.Revision = &archive, 2
	retired := fieldDecode[issueFieldDefinitionView](t, call("PUT", definitions+"/"+selectField.ID, in, 200))
	call("PUT", values+"/"+retired.ID, update(retired, 1, nil), 409)
	found := false
	for _, entry := range fieldDecode[issueFieldValuesView](t, call("GET", values, nil, 200)).Fields {
		if entry.Definition.ID == retired.ID {
			found = true
			if !entry.Definition.Archived || entry.Value != windows.ID {
				t.Fatalf("archive changed saved value: %+v", entry)
			}
		}
	}
	if !found {
		t.Fatal("archived field with a saved value was hidden")
	}

	secondValues := issues + second.ID + "/fields"
	boolean := fields[fieldBoolean]
	call("PUT", secondValues+"/"+boolean.ID, update(boolean, 0, false), 200)
	// Both requests carry an identical absent revision. Only one may win.
	codes := make(chan int, 2)
	for _, value := range []int{1, 2} {
		go func() {
			body, _ := json.Marshal(update(integer, 0, value))
			req := httptest.NewRequest("PUT", secondValues+"/"+integer.ID, bytes.NewReader(body))
			req.Header.Set("X-Test-Actor", owner)
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, req)
			codes <- w.Code
		}()
	}
	if a, b := <-codes, <-codes; !((a == 200 && b == 409) || (a == 409 && b == 200)) {
		t.Fatalf("concurrent same-revision updates %d / %d", a, b)
	}
	call("DELETE", issues+first.ID, nil, 204)
	call("GET", values, nil, 404)
	var left, other int64
	if err := s.orm.Model(&slstore.IssueFieldValue{}).Where("repository_id=? AND issue_id=?", seed.repository, first.ID).Count(&left).Error; err != nil || left != 0 {
		t.Fatalf("deleted issue left field values or clear tombstones: %d, %v", left, err)
	}
	if err := s.orm.Model(&slstore.IssueFieldValue{}).Where("repository_id=? AND issue_id=?", seed.repository, second.ID).Count(&other).Error; err != nil || other != 2 {
		t.Fatalf("cleanup removed another issue's values: %d, %v", other, err)
	}
}

func TestIssueFieldsHonorExactRepositoryVisibilityAndWriteScope(t *testing.T) {
	s, seed := newIssueTestStore(t)
	const owner = "repo-owner-1"
	for actor, role := range map[string]string{"field-reader": "read", "field-writer": "write", "field-outsider": ""} {
		if _, err := s.db.Exec("INSERT INTO users(id,username,email,created_at) VALUES (?,?,?,'2026-12-17')", actor, actor, actor+"@example.test"); err != nil {
			t.Fatal(err)
		}
		if role != "" {
			insertIssueCollaborator(t, s, seed.repository, actor, role)
		}
	}
	otherRepo := uuid.NewString()
	insertIssueRepository(t, s, seed, otherRepo, "private")
	item, err := s.createIssue(t.Context(), seed.repository, owner, "Existing private issue", "body", issueCreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	otherIssue, err := s.createIssue(t.Context(), otherRepo, owner, "Another private issue", "body", issueCreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	resolve := func(r *http.Request) (string, error) { return r.Header.Get("X-Test-Actor"), nil }
	mux := http.NewServeMux()
	Register(mux, s.db, resolve)
	prefix := func(repo string) string { return "/api/v1/repos/" + repo }
	definitions := prefix(seed.repository) + "/issue-fields"
	values := prefix(seed.repository) + "/issues/" + item.ID + "/fields"
	creation := issueFieldDefinitionInput{Name: "Private field", Kind: fieldText}
	field := fieldDecode[issueFieldDefinitionView](t, fieldRequest(t, mux, "POST", definitions, owner, creation, 201))
	foreign := fieldDecode[issueFieldDefinitionView](t, fieldRequest(t, mux, "POST", prefix(otherRepo)+"/issue-fields", owner,
		issueFieldDefinitionInput{Name: "Another field", Kind: fieldText}, 201))
	set := map[string]any{"definition_revision": 1, "revision": 0, "value": "Saved value"}
	fieldRequest(t, mux, "GET", definitions, "field-writer", nil, 403)
	fieldRequest(t, mux, "POST", definitions, "field-writer", creation, 403)
	fieldRequest(t, mux, "GET", values, "", nil, 404)
	fieldRequest(t, mux, "GET", values, "field-outsider", nil, 404)
	fieldRequest(t, mux, "GET", prefix(otherRepo)+"/issues/"+item.ID+"/fields", owner, nil, 404)
	fieldRequest(t, mux, "PUT", prefix(seed.repository)+"/issues/"+otherIssue.ID+"/fields/"+field.ID, owner, set, 404)
	fieldRequest(t, mux, "PUT", values+"/"+foreign.ID, owner, set, 404)
	reader := fieldDecode[issueFieldValuesView](t, fieldRequest(t, mux, "GET", values, "field-reader", nil, 200))
	if reader.CanEdit || len(reader.Fields) != 1 || reader.Fields[0].Value != nil {
		t.Fatalf("reader's authorized view was mutable: %+v", reader)
	}
	fieldRequest(t, mux, "PUT", values+"/"+field.ID, "field-reader", set, 403)
	fieldRequest(t, mux, "PUT", values+"/"+field.ID, "field-writer", set, 200)
	if _, err := s.db.Exec("DELETE FROM repository_collaborators WHERE user_id='field-writer' AND repository_id=?", seed.repository); err != nil {
		t.Fatal(err)
	}
	fieldRequest(t, mux, "GET", values, "field-writer", nil, 404)
	fieldRequest(t, mux, "PUT", values+"/"+field.ID, "field-writer", set, 404)
	if _, err := s.db.Exec("UPDATE repositories SET archived=TRUE WHERE id=?", seed.repository); err != nil {
		t.Fatal(err)
	}
	archived := fieldDecode[issueFieldValuesView](t, fieldRequest(t, mux, "GET", values, owner, nil, 200))
	if archived.CanEdit || !strings.Contains(archived.Restriction, "archived") || archived.Fields[0].Value != "Saved value" {
		t.Fatalf("archived repository did not retain a read-only value: %+v", archived)
	}
	fieldRequest(t, mux, "PUT", values+"/"+field.ID, owner, set, 403)
	fieldRequest(t, mux, "POST", definitions, owner, creation, 403)
	if _, err := s.db.Exec("UPDATE repositories SET archived=FALSE WHERE id=?", seed.repository); err != nil {
		t.Fatal(err)
	}
	config, err := instanceconfig.Open(filepath.Join(t.TempDir(), "sourcelab.toml"), instanceconfig.Options{
		Getenv: func(key string) (string, bool) { return "true", key == "SOURCELAB_READ_ONLY" },
	})
	if err != nil {
		t.Fatal(err)
	}
	readOnly := http.NewServeMux()
	RegisterWithConfiguration(readOnly, s.db, resolve, config)
	inspected := fieldDecode[issueFieldValuesView](t, fieldRequest(t, readOnly, "GET", values, owner, nil, 200))
	if inspected.CanEdit || !strings.Contains(inspected.Restriction, "read-only") || inspected.Fields[0].Value != "Saved value" {
		t.Fatalf("read-only mode did not preserve inspection: %+v", inspected)
	}
	fieldRequest(t, readOnly, "PUT", values+"/"+field.ID, owner, set, 403)
	fieldRequest(t, readOnly, "POST", definitions, owner, creation, 403)
	if _, err := s.db.Exec("UPDATE repositories SET issues_enabled=FALSE WHERE id=?", seed.repository); err != nil {
		t.Fatal(err)
	}
	fieldRequest(t, mux, "GET", values, owner, nil, 409)
	fieldRequest(t, mux, "PUT", values+"/"+field.ID, owner, set, 409)
}

func fieldRequest(t *testing.T, mux http.Handler, method, path, actor string, body any, status int) []byte {
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(method, path, bytes.NewReader(b))
	r.Header.Set("X-Test-Actor", actor)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != status {
		t.Fatalf("%s %s got %d %s; expected %d", method, path, w.Code, w.Body, status)
	}
	if strings.Contains(path, "/fields") || strings.Contains(path, "/issue-fields") {
		if got := w.Header().Get("Cache-Control"); got != "private, no-store" {
			t.Fatalf("viewer-specific issue fields cache-control = %q", got)
		}
	}
	if status >= 400 && strings.Contains(w.Body.String(), "Saved value") {
		t.Fatal("rejected request leaked an issue field value")
	}
	return w.Body.Bytes()
}

func fieldDecode[T any](t *testing.T, raw []byte) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}
