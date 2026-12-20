package repoapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Open-VCS/SourceLab/internal/listpage"
	"github.com/Open-VCS/SourceLab/internal/lore"
	"github.com/Open-VCS/SourceLab/internal/worksearch"
	"gorm.io/gorm"
)

func (s *Server) workbenchRepo(w http.ResponseWriter, r *http.Request) (string, *repository, bool) {
	user, ok := s.caller(w, r, false)
	if !ok {
		return "", nil, false
	}
	return s.workbenchRepoAs(w, r, user)
}

func (s *Server) workbenchRepoAs(w http.ResponseWriter, r *http.Request, user string) (string, *repository, bool) {
	w.Header().Set("Cache-Control", "private, no-store")
	id := r.PathValue("repo_id")
	if !isUUID(id) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid repository ID")
		return "", nil, false
	}
	repo, err := s.repositoryForView(r.Context(), id, user)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return "", nil, false
	}
	return user, repo, true
}

type workbenchBranch struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Category  string `json:"category"`
	Revision  string `json:"revision"`
	Current   bool   `json:"current"`
	CreatedAt string `json:"created_at,omitempty"`
}

func (s *Server) listWorkbenchBranches(w http.ResponseWriter, r *http.Request) {
	user, repo, ok := s.workbenchRepo(w, r)
	if !ok || !s.requireLore(w, r) {
		return
	}
	if s.publicWorkbenchCatalog(w, r, user, repo, false) {
		return
	}
	dir, err := s.repositoryWorkspace(r.Context(), repo)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "repository storage is unavailable")
		return
	}
	list, err := s.readWorkbenchBranches(r.Context(), dir, user)
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "unable to list readable Lore branches")
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Branches    []workbenchBranch `json:"branches"`
		PushUpdates bool              `json:"push_updates,omitempty"`
	}{list, user != "" && !repo.Archived && s.nativeBranchUpdatesAvailable()})
}

func (s *Server) readWorkbenchBranches(ctx context.Context, dir, user string) ([]workbenchBranch, error) {
	args := []string{"branch", "list"}
	if s.remote != "" {
		args = []string{"--remote", "branch", "list"}
	}
	events, err := s.runLoreLimited(ctx, dir, user, s.remote == "", args...)
	if err != nil {
		return nil, err
	}
	return parseWorkbenchBranches(events), nil
}

func parseWorkbenchBranches(events []loreEvent) []workbenchBranch {
	list := make([]workbenchBranch, 0)
	for _, event := range events {
		if event.TagName != "branchListEntry" {
			continue
		}
		var raw struct {
			pullBranch
			Current bool  `json:"isCurrent"`
			Created int64 `json:"created"`
		}
		if json.Unmarshal(event.Data, &raw) != nil || raw.Archived || raw.Name == "" || raw.ID == "" ||
			len(raw.Latest) != 64 || !isRevisionHash(raw.Latest) || strings.Trim(raw.Latest, "0") == "" {
			continue
		}
		list = append(list, workbenchBranch{ID: raw.ID, Name: raw.Name, Category: raw.Category, Revision: raw.Latest, Current: raw.Current, CreatedAt: loreMillis(raw.Created)})
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].Current != list[j].Current {
			return list[i].Current
		}
		if list[i].Category != list[j].Category {
			return list[i].Category < list[j].Category
		}
		return list[i].Name < list[j].Name
	})
	return list
}

func (s *Server) findWorkbenchFiles(w http.ResponseWriter, r *http.Request) {
	user, repo, ok := s.workbenchRepo(w, r)
	if !ok || !s.requireLore(w, r) {
		return
	}
	needle := strings.TrimSpace(r.URL.Query().Get("q"))
	revision := r.URL.Query().Get("revision")
	if needle == "" || utf8.RuneCountInString(needle) > 128 || !validWorkbenchRevision(revision) {
		fail(w, r, http.StatusUnprocessableEntity, "provide a file name or path and a valid revision")
		return
	}
	if view, ok := s.publicCodeHTTP(w, r, user, repo); !ok {
		return
	} else if view != nil {
		s.servePublicFinder(w, r, user, view, needle)
		return
	}
	dir, err := s.repositoryWorkspace(r.Context(), repo)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "repository storage is unavailable")
		return
	}
	args := []string{"repository", "dump"}
	if revision != "" {
		args = append(args, "--revision", revision)
	} else {
		s.syncFromRemote(r.Context(), dir, user)
	}
	events, err := s.runLoreLimited(r.Context(), dir, user, true, args...)
	if err != nil && s.remote != "" && !errors.Is(err, lore.ErrOutputLimit) {
		events, err = s.runLoreLimited(r.Context(), dir, user, false, args...)
	}
	if errors.Is(err, lore.ErrOutputLimit) {
		fail(w, r, http.StatusRequestEntityTooLarge, "repository tree is too large to search in the browser")
		return
	}
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "unable to search the selected Lore revision")
		return
	}
	needle = strings.ToLower(needle)
	items := make([]treeEntryResponse, 0)
	truncated := false
	seen := make(map[string]struct{})
	for _, ev := range events {
		if ev.TagName != "repositoryStateDumpNode" {
			continue
		}
		var node loreDumpNode
		if json.Unmarshal(ev.Data, &node) != nil || strings.HasPrefix(node.TypeData, "child") {
			continue
		}
		name := node.Name
		if node.isRepositoryLink() {
			name = strings.TrimSuffix(name, "/")
		}
		if !validRepositoryPath(name) || !strings.Contains(strings.ToLower(name), needle) {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		if len(items) == 100 {
			truncated = true
			break
		}
		items = append(items, treeEntryResponse{Path: name, Kind: "file"})
	}
	writeJSON(w, http.StatusOK, struct {
		Items     []treeEntryResponse `json:"items"`
		Truncated bool                `json:"truncated"`
	}{items, truncated})
}

func validWorkbenchRevision(revision string) bool {
	return revision == "" || len(revision) <= 64 && isRevisionHash(revision)
}

func (s *Server) workbenchStar(w http.ResponseWriter, r *http.Request) {
	user, repo, ok := s.workbenchRepo(w, r)
	if !ok {
		return
	}
	var numbers struct {
		Total int
		Mine  int
	}
	err := s.orm.WithContext(r.Context()).Raw(`SELECT COUNT(*) AS total, COALESCE(SUM(CASE WHEN user_id = ? THEN 1 ELSE 0 END), 0) AS mine FROM user_work_stars WHERE repository_id = ?`, user, repo.ID).Scan(&numbers).Error
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "unable to load repository stars")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"starred": numbers.Mine > 0, "count": numbers.Total})
}

type workbenchPull struct {
	ID           string `json:"id"`
	Number       *int64 `json:"number,omitempty" gorm:"column:work_number"`
	Title        string `json:"title"`
	State        string `json:"state"`
	Draft        bool   `json:"draft,omitempty"`
	SourceBranch string `json:"source_branch"`
	TargetBranch string `json:"target_branch"`
	UpdatedAt    string `json:"updated_at"`
	Href         string `json:"href"`
}

func (s *Server) listWorkbenchPulls(w http.ResponseWriter, r *http.Request) {
	user, ok := s.caller(w, r, false)
	if ok {
		s.readRepositoryPulls(w, r, user)
	}
}

func (s *Server) readRepositoryPulls(w http.ResponseWriter, r *http.Request, actor string) {
	_, repo, ok := s.workbenchRepoAs(w, r, actor)
	if !ok {
		return
	}
	if !repo.PullsEnabled {
		fail(w, r, http.StatusNotFound, "pull requests are disabled for this repository")
		return
	}
	const legacySize, legacyMaxOffset = 25, 10000
	values := r.URL.Query()
	legacy := values.Has("offset")
	offset, limit := 0, legacySize
	var page listpage.Request
	if legacy {
		if values.Has("page") {
			fail(w, r, http.StatusBadRequest, "use page or offset, not both")
			return
		}
		if raw := values.Get("offset"); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil || n < 0 || n > legacyMaxOffset {
				fail(w, r, http.StatusBadRequest, "invalid page offset")
				return
			}
			offset = n
		}
	} else {
		var err error
		page, err = listpage.Parse(values, s.configuration.RepositoryWorkItemsPerPage())
		if err != nil {
			fail(w, r, http.StatusBadRequest, err.Error())
			return
		}
		offset, limit = page.Offset(), page.Size
	}
	query := s.orm.WithContext(r.Context()).Table("pull_requests").
		Where("repository_id = ? AND state <> 'deleted'", repo.ID)
	switch state := r.URL.Query().Get("state"); state {
	case "":
	case "open", "merged":
		query = query.Where("state = ?", state)
	case "closed":
		query = query.Where("state IN ?", []string{"closed", "merged"})
	default:
		fail(w, r, http.StatusBadRequest, "invalid pull request state")
		return
	}
	if term := strings.TrimSpace(r.URL.Query().Get("q")); term != "" {
		if !utf8.ValidString(term) || len(term) > worksearch.MaxBytes || strings.ContainsRune(term, 0) {
			fail(w, r, http.StatusBadRequest, "invalid pull request search")
			return
		}
		pattern := worksearch.Pattern(term)
		query = query.Where(`(LOWER(title) LIKE ? ESCAPE '!' OR LOWER(description) LIKE ? ESCAPE '!'
			OR LOWER(source_branch) LIKE ? ESCAPE '!' OR LOWER(target_branch) LIKE ? ESCAPE '!')`,
			pattern, pattern, pattern, pattern)
	}
	items := make([]workbenchPull, 0)
	var total int64
	if !legacy {
		if err := query.Session(&gorm.Session{}).Count(&total).Error; err != nil {
			fail(w, r, http.StatusInternalServerError, "unable to count repository pull requests")
			return
		}
	}
	if legacy || int64(offset) < total {
		if err := query.Select("id,work_number,title,state,source_branch,target_branch,updated_at,draft").
			Order("updated_at DESC, id ASC").Limit(limit + 1).Offset(offset).Scan(&items).Error; err != nil {
			fail(w, r, http.StatusInternalServerError, "unable to load repository pull requests")
			return
		}
	}
	var next *int
	if len(items) > limit {
		items = items[:limit]
		if offset <= legacyMaxOffset-limit {
			value := offset + limit
			next = &value
		}
	}
	if len(items) > 0 {
		namespace, err := s.repositoryRouteNamespace(r.Context(), repo)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, "unable to load pull request links")
			return
		}
		href := "/" + url.PathEscape(namespace) + "/" + url.PathEscape(repo.Slug) + "/pulls/"
		for i := range items {
			items[i].Href = href + url.PathEscape(items[i].ID)
		}
	}
	if legacy {
		writeJSON(w, http.StatusOK, struct {
			Items []workbenchPull `json:"items"`
			Next  *int            `json:"next_offset"`
		}{items, next})
		return
	}
	writeJSON(w, http.StatusOK, struct {
		listpage.Result[workbenchPull]
		Next *int `json:"next_offset"`
	}{listpage.NewResult(items, int(total), page), next})
}

func (s *Server) attachHistoryAuthors(ctx context.Context, entries []historyEntryResponse) {
	ids := make([]string, 0)
	seen := make(map[string]bool)
	for _, entry := range entries {
		if entry.authorID != "" && !seen[entry.authorID] {
			seen[entry.authorID] = true
			ids = append(ids, entry.authorID)
		}
	}
	if len(ids) == 0 || s.orm == nil {
		return
	}
	var authors []struct{ ID, Username string }
	if s.orm.WithContext(ctx).Table("users").Select("id, username").Where("id IN ?", ids).Scan(&authors).Error != nil {
		return
	}
	names := make(map[string]string, len(authors))
	for _, author := range authors {
		names[author.ID] = author.Username
	}
	for i := range entries {
		entries[i].Author = names[entries[i].authorID]
	}
}
