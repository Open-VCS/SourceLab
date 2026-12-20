package repoapi

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"os"
	"time"
	"unicode/utf8"

	"github.com/Open-VCS/SourceLab/internal/repositorywiki"
	"gorm.io/gorm"
)

// Keep idle browser polling from occupying the native server under load.
var wikiRevisionProbes = make(chan struct{}, 8)

// A lightweight revision check does not fetch Markdown or scan the index.
type wikiRevisionView struct {
	State     string `json:"state"`
	Revision  string `json:"revision"`
	CanEdit   bool   `json:"can_edit"`
	CanManage bool   `json:"can_manage"`
	LoreURL   string `json:"lore_url"`
}

type wikiHome struct {
	State        string       `json:"state"`
	CanCreate    bool         `json:"can_create"`
	CanEdit      bool         `json:"can_edit"`
	CanManage    bool         `json:"can_manage"`
	Markdown     string       `json:"markdown"`
	Revision     string       `json:"revision"`
	LoreURL      string       `json:"lore_url"`
	Path         string       `json:"path,omitempty"`
	Pages        []string     `json:"pages,omitempty"`
	IndexLimited bool         `json:"index_limited,omitempty"`
	History      *wikiHistory `json:"history,omitempty"`
}

func (s *Server) getWikiHome(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.caller(w, r, false)
	if !ok || !s.requireLore(w, r) {
		return
	}
	id := r.PathValue("repo_id")
	if !isUUID(id) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid repository ID")
		return
	}
	page := wikiSelectedPage(r.URL.Query().Get("page"))
	if !validWikiPageName(page) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid wiki page path")
		return
	}
	revisionOnly := r.URL.Query().Get("revision_only") == "1"
	ctx := r.Context()
	if revisionOnly {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
	}
	parent, err := s.repositoryForView(ctx, id, actor)
	if err != nil {
		problem := normalizeError(err)
		fail(w, r, problem.status, problem.message)
		return
	}
	var binding repositorywiki.Binding
	found := s.orm.WithContext(ctx).Where("repository_id=?", parent.ID).Take(&binding).Error
	if found != nil && !errors.Is(found, gorm.ErrRecordNotFound) {
		fail(w, r, http.StatusInternalServerError, "could not read wiki status")
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	if found != nil || binding.State != repositorywiki.StateActive {
		admin, err := s.canAdmin(ctx, parent, actor)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, "could not check wiki permissions")
			return
		}
		state := "not_created"
		canCreate := admin && !parent.Archived && parent.LoreRepositoryID != nil && *parent.LoreRepositoryID != ""
		if found == nil && binding.State == repositorywiki.StateDisabled {
			state, canCreate = repositorywiki.StateDisabled, false
		}
		if binding.State == repositorywiki.StatePreparing && admin {
			state = repositorywiki.StatePreparing
		}
		if revisionOnly {
			writeJSON(w, http.StatusOK, wikiRevisionView{State: state, CanManage: state == repositorywiki.StateDisabled && admin})
			return
		}
		writeJSON(w, http.StatusOK, wikiHome{State: state, CanCreate: canCreate, CanManage: state == repositorywiki.StateDisabled && admin})
		return
	}
	if revisionOnly {
		select {
		case wikiRevisionProbes <- struct{}{}:
			defer func() { <-wikiRevisionProbes }()
		default:
			fail(w, r, http.StatusServiceUnavailable, "native wiki revision checks are busy")
			return
		}
	}
	// For anonymous, public reads use the parent owner's server credential for
	// this bounded read only. Recheck anonymous visibility before responding.
	reader := actor
	if reader == "" {
		reader = parent.OwnerID
	}
	workspace, err := s.managedWorkspace(binding.StorageID, binding.LoreID)
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "wiki workspace is unavailable")
		return
	}
	token, err := s.accessToken(ctx, reader)
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "native wiki credential is unavailable")
		return
	}
	branch, tip, err := s.wikiPosition(ctx, binding, workspace, token)
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "could not verify the native wiki revision")
		return
	}
	if revisionOnly {
		view, err := s.liveWikiRevision(ctx, actor, binding, tip)
		if err != nil {
			problem := normalizeError(err)
			fail(w, r, problem.status, problem.message)
			return
		}
		writeJSON(w, http.StatusOK, view)
		return
	}
	if err := s.checkWikiPageFile(ctx, workspace, token, binding.LoreID, tip, page); err != nil {
		problem := normalizeError(err)
		fail(w, r, problem.status, problem.message)
		return
	}
	temp, err := s.fetchFileTemp(ctx, workspace, reader, page, tip)
	if err != nil {
		fail(w, r, http.StatusNotFound, "wiki page not found at this revision")
		return
	}
	defer temp.cleanup()
	stat, err := os.Lstat(temp.path)
	if err != nil || !stat.Mode().IsRegular() {
		fail(w, r, http.StatusUnsupportedMediaType, "wiki page is not a regular file")
		return
	}
	if stat.Size() > maxWikiHomeBytes {
		fail(w, r, http.StatusRequestEntityTooLarge, "wiki page exceeds the 256 KiB web limit")
		return
	}
	data, size, truncated, err := readFilePreview(temp.path)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "could not read the wiki page")
		return
	}
	if truncated || size > maxWikiHomeBytes {
		fail(w, r, http.StatusRequestEntityTooLarge, "wiki page exceeds the 256 KiB web limit")
		return
	}
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		fail(w, r, http.StatusUnsupportedMediaType, "wiki page is not UTF-8 Markdown")
		return
	}
	var history *wikiHistory
	if r.URL.Query().Get("history") == "1" {
		result, err := s.recentWikiHistory(ctx, workspace, token, binding.LoreID, branch, tip, page)
		if err != nil {
			fail(w, r, http.StatusServiceUnavailable, "could not verify recent wiki history; try again")
			return
		}
		history = &result
	}
	pages, limited := s.wikiPages(ctx, workspace, token, binding.LoreID, tip)
	view, err := s.liveWikiRevision(ctx, actor, binding, tip)
	if err != nil {
		problem := normalizeError(err)
		fail(w, r, problem.status, problem.message)
		return
	}
	writeJSON(w, http.StatusOK, wikiHome{State: view.State, CanManage: view.CanManage, CanEdit: view.CanEdit, Markdown: string(data), Revision: view.Revision, LoreURL: view.LoreURL, Path: page, Pages: pages, IndexLimited: limited, History: history})
}

func (s *Server) liveWikiRevision(ctx context.Context, actor string, binding repositorywiki.Binding, tip string) (wikiRevisionView, error) {
	parent, err := s.recheckWikiRead(ctx, actor, binding)
	if err != nil {
		return wikiRevisionView{}, err
	}
	canManage, err := s.canAdmin(ctx, parent, actor)
	if err != nil {
		return wikiRevisionView{}, &apiError{http.StatusInternalServerError, "could not check wiki permissions"}
	}
	canEdit := false
	if actor != "" && !parent.Archived {
		canEdit, _ = s.hasRepositoryPermission(ctx, parent, actor, permPushRepository)
	}
	return wikiRevisionView{State: repositorywiki.StateActive, Revision: tip, CanEdit: canEdit, CanManage: canManage, LoreURL: s.wikiCloneURL(binding.RemoteName)}, nil
}

// Confirm the parent and attachment binding after native work, before
// returning any bytes from a potentially revoked wiki.
func (s *Server) recheckWikiRead(ctx context.Context, actor string, binding repositorywiki.Binding) (*repository, error) {
	parent, err := s.repositoryForView(ctx, binding.RepositoryID, actor)
	if err != nil {
		return nil, err
	}
	var active bool
	err = s.orm.WithContext(ctx).Raw("SELECT EXISTS(SELECT 1 FROM repository_wikis WHERE repository_id=? AND lore_id=? AND state=?)",
		binding.RepositoryID, binding.LoreID, repositorywiki.StateActive).Row().Scan(&active)
	if err != nil || !active {
		return nil, &apiError{http.StatusNotFound, "wiki is no longer active"}
	}
	return parent, nil
}

func (s *Server) wikiCloneURL(nativeName string) string {
	if s.publicRemote == "" {
		return ""
	}
	return s.publicRemote + "/" + nativeName
}
