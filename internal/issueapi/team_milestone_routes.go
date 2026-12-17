package issueapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/Open-VCS/SourceLab/internal/worksearch"
)

type teamMilestoneEdit struct {
	Title    string `json:"title"`
	State    string `json:"state"`
	Revision *int64 `json:"revision"`
}

func registerTeamMilestones(mux *http.ServeMux, s *sqlStore, userID func(*http.Request) (string, error)) {
	h := handler{userID: userID}
	const path = "/api/v1/teams/{team_id}/milestones"
	const single = path + "/{milestone_id}"
	type action func(http.ResponseWriter, *http.Request, string, string, string) (any, int, error)
	register := func(pattern string, fn action) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "private, no-store")
			actor, ok := h.authenticate(w, r)
			if !ok {
				return
			}
			team, id := r.PathValue("team_id"), r.PathValue("milestone_id")
			if !validUUID(team) || (id != "" && !validUUID(id)) {
				writeStoreError(w, errNotFound)
				return
			}
			body, status, err := fn(w, r, team, actor, id)
			if err != nil {
				writeStoreError(w, err)
				return
			}
			if status != 0 {
				writeJSON(w, status, body)
			}
		})
	}
	readPage := func(w http.ResponseWriter, r *http.Request) (int, bool) {
		p, err := parsePagination(r)
		if err != nil || p.page > 10000 {
			writeError(w, 400, "invalid page")
			return 0, false
		}
		return (p.page - 1) * teamMilestonePageSize, true
	}
	register("GET "+path, func(w http.ResponseWriter, r *http.Request, team, actor, id string) (any, int, error) {
		offset, ok := readPage(w, r)
		if !ok {
			return nil, 0, nil
		}
		items, err := s.listTeamMilestones(r.Context(), team, actor, offset)
		return items, 200, err
	})
	edit := func(w http.ResponseWriter, r *http.Request, team, actor, id string) (any, int, error) {
		var body teamMilestoneEdit
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		d.DisallowUnknownFields()
		if d.Decode(&body) != nil || !errors.Is(d.Decode(new(any)), io.EOF) {
			writeError(w, 400, "invalid milestone fields")
			return nil, 0, nil
		}
		title := strings.TrimSpace(body.Title)
		if !validTitle(title) {
			writeError(w, 422, "enter a title between 1 and 255 characters")
			return nil, 0, nil
		}
		if id == "" {
			if body.State != "" || body.Revision != nil {
				writeError(w, 422, "new milestones start open; supply only the title")
				return nil, 0, nil
			}
			created, err := s.createTeamMilestone(r.Context(), team, actor, title)
			return map[string]string{"id": created}, 201, err
		}
		if body.Revision == nil || *body.Revision < 1 || !validMilestoneState(body.State) {
			writeError(w, 422, "include the current revision and an open or closed state")
			return nil, 0, nil
		}
		err := s.updateTeamMilestone(r.Context(), team, actor, id, title, body.State, *body.Revision)
		return map[string]string{"id": id}, 200, err
	}
	register("POST "+path, edit)
	register("PATCH "+single, edit)
	register("GET "+single+"/issues", func(w http.ResponseWriter, r *http.Request, team, actor, id string) (any, int, error) {
		offset, ok := readPage(w, r)
		if !ok {
			return nil, 0, nil
		}
		q := r.URL.Query()
		candidates := q.Has("q")
		query := strings.TrimSpace(q.Get("q"))
		if candidates && (query == "" || len(query) > worksearch.MaxBytes) {
			writeError(w, 400, "enter a search term within 256 bytes")
			return nil, 0, nil
		}
		items, err := s.teamMilestoneItems(r.Context(), team, actor, id, query, candidates, offset)
		return items, 200, err
	})
	link := func(w http.ResponseWriter, r *http.Request, team, actor, id string) (any, int, error) {
		issue := r.PathValue("issue_id")
		if !validUUID(issue) {
			return nil, 0, errNotFound
		}
		err := s.linkTeamMilestone(r.Context(), team, actor, id, issue, r.Method == http.MethodPut)
		return map[string]string{"id": id}, 200, err
	}
	register("PUT "+single+"/issues/{issue_id}", link)
	register("DELETE "+single+"/issues/{issue_id}", link)
}
