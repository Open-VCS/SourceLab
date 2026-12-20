package issueapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
)

type issueFieldAPI struct {
	h      *handler
	store  *sqlStore
	config *instanceconfig.Manager
}

func registerIssueFields(mux *http.ServeMux, st *sqlStore, userID func(*http.Request) (string, error), config *instanceconfig.Manager) {
	api := issueFieldAPI{&handler{userID: userID}, st, config}
	const definitions = "/api/v1/repos/{repo_id}/issue-fields"
	const values = "/api/v1/repos/{repo_id}/issues/{issue_id}/fields"
	mux.HandleFunc("GET "+definitions, api.definitions)
	mux.HandleFunc("POST "+definitions, api.saveDefinition)
	mux.HandleFunc("PUT "+definitions+"/{field_id}", api.saveDefinition)
	mux.HandleFunc("GET "+values, api.values)
	mux.HandleFunc("PUT "+values+"/{field_id}", api.saveValue)
}

func issueFieldIDs(w http.ResponseWriter, r *http.Request, parts ...string) bool {
	w.Header().Set("Cache-Control", "private, no-store")
	for _, part := range parts {
		if !validUUID(r.PathValue(part)) {
			writeError(w, http.StatusUnprocessableEntity, "invalid repository, issue or field ID")
			return false
		}
	}
	return true
}

func decodeIssueField(w http.ResponseWriter, r *http.Request, out any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(out); err != nil || !errors.Is(decoder.Decode(new(any)), io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid issue field request")
		return false
	}
	return true
}

func (a issueFieldAPI) editor(w http.ResponseWriter, r *http.Request) (string, bool) {
	actor, ok := a.h.authenticate(w, r)
	if !ok {
		return "", false
	}
	if a.config.ReadOnlyMode() {
		writeError(w, http.StatusForbidden, "This SourceLab instance is read-only.")
		return "", false
	}
	return actor, true
}

func (a issueFieldAPI) definitions(w http.ResponseWriter, r *http.Request) {
	if !issueFieldIDs(w, r, "repo_id") {
		return
	}
	actor, ok := a.h.authenticate(w, r)
	if !ok {
		return
	}
	out, err := a.store.readIssueFieldDefinitions(r.Context(), strings.ToLower(r.PathValue("repo_id")), actor, a.config)
	if err != nil {
		writeIssueFieldError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a issueFieldAPI) saveDefinition(w http.ResponseWriter, r *http.Request) {
	if !issueFieldIDs(w, r, "repo_id") || (r.Method == http.MethodPut && !issueFieldIDs(w, r, "field_id")) {
		return
	}
	actor, ok := a.editor(w, r)
	if !ok {
		return
	}
	var in issueFieldDefinitionInput
	if !decodeIssueField(w, r, &in) {
		return
	}
	out, err := a.store.saveIssueFieldDefinition(r.Context(), strings.ToLower(r.PathValue("repo_id")),
		strings.ToLower(r.PathValue("field_id")), actor, in)
	if err != nil {
		writeIssueFieldError(w, err)
		return
	}
	if r.Method == http.MethodPost {
		writeJSON(w, http.StatusCreated, out)
	} else {
		writeJSON(w, http.StatusOK, out)
	}
}

func (a issueFieldAPI) values(w http.ResponseWriter, r *http.Request) {
	if !issueFieldIDs(w, r, "repo_id", "issue_id") {
		return
	}
	out, err := a.store.readIssueFieldValues(r.Context(), strings.ToLower(r.PathValue("repo_id")),
		strings.ToLower(r.PathValue("issue_id")), a.h.optionalCaller(r), a.config)
	if err != nil {
		writeIssueFieldError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a issueFieldAPI) saveValue(w http.ResponseWriter, r *http.Request) {
	if !issueFieldIDs(w, r, "repo_id", "issue_id", "field_id") {
		return
	}
	actor, ok := a.editor(w, r)
	if !ok {
		return
	}
	var in issueFieldValueInput
	if !decodeIssueField(w, r, &in) {
		return
	}
	if in.DefinitionRevision < 1 || in.Revision == nil || *in.Revision < 0 || in.Value == nil {
		writeError(w, http.StatusUnprocessableEntity, "supply field and value revisions and a value or null")
		return
	}
	out, err := a.store.saveIssueFieldValue(r.Context(), strings.ToLower(r.PathValue("repo_id")), strings.ToLower(r.PathValue("issue_id")),
		strings.ToLower(r.PathValue("field_id")), actor, in)
	if err != nil {
		writeIssueFieldError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}
