package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func databaseMatrixIssueFields(t *testing.T, app http.Handler, admin, reader []*http.Cookie, repo, issue string) {
	t.Helper()
	call := func(method, path, body string, cookies []*http.Cookie, status int) *httptest.ResponseRecorder {
		t.Helper()
		return databaseMatrixRequest(t, app, method, path, body, cookies, status)
	}
	base := "/api/v1/repos/" + repo
	values := base + "/issues/" + issue + "/fields"
	create := func(name, kind string) string {
		t.Helper()
		body := fmt.Sprintf(`{"name":%q,"kind":%q}`, name, kind)
		created := call(http.MethodPost, base+"/issue-fields", body, admin, http.StatusCreated)
		var field struct{ ID string }
		if err := json.Unmarshal(created.Body.Bytes(), &field); err != nil || field.ID == "" {
			t.Fatalf("decode %s field: %v: %s", kind, err, created.Body)
		}
		return field.ID
	}
	flags, count := create("Matrix verified", "boolean"), create("Matrix count", "integer")
	const zero = `{"definition_revision":1,"revision":0,"value":0}`
	const no = `{"definition_revision":1,"revision":0,"value":false}`
	const clear = `{"definition_revision":1,"revision":1,"value":null}`
	call(http.MethodPut, values+"/"+flags, no, reader, http.StatusForbidden)
	call(http.MethodPut, values+"/"+flags, no, admin, http.StatusOK)
	call(http.MethodPut, values+"/"+count, zero, admin, http.StatusOK)

	project := func(wants map[string]string) {
		t.Helper()
		got := call(http.MethodGet, values, "", reader, http.StatusOK)
		var view struct {
			CanEdit bool `json:"can_edit"`
			Fields  []struct {
				Definition struct{ ID string }
				Value      json.RawMessage
			}
		}
		if err := json.Unmarshal(got.Body.Bytes(), &view); err != nil || view.CanEdit || len(view.Fields) != len(wants) {
			t.Fatalf("invalid typed field projection: %v: %s", err, got.Body)
		}
		for _, field := range view.Fields {
			if want := wants[field.Definition.ID]; string(field.Value) != want {
				t.Fatalf("field %s: raw value %s, want %s", field.Definition.ID, field.Value, want)
			}
		}
	}
	project(map[string]string{flags: "false", count: "0"})
	call(http.MethodPut, values+"/"+flags, clear, admin, http.StatusOK)
	call(http.MethodPut, values+"/"+flags, no, admin, http.StatusConflict)
	project(map[string]string{flags: "null", count: "0"})
}
