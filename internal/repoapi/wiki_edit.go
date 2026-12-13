package repoapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/Open-VCS/SourceLab/internal/persistfile"
	"github.com/Open-VCS/SourceLab/internal/repositorywiki"
	"gorm.io/gorm"
)

const wikiHomeFile = "Home.md"

func validWikiMarkdown(markdown string) bool {
	return len(markdown) <= maxWikiHomeBytes && utf8.ValidString(markdown) &&
		strings.IndexByte(markdown, 0) < 0 && strings.TrimSpace(markdown) != ""
}

func (s *Server) updateWikiHome(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.caller(w, r, true)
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
	var body struct {
		Markdown         string `json:"markdown"`
		ExpectedRevision string `json:"expected_revision"`
		CreateOnly       bool   `json:"create_only"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 6*maxWikiHomeBytes+1024)
	if err := decodeJSON(r, &body); err != nil {
		fail(w, r, http.StatusBadRequest, "invalid wiki page request")
		return
	}
	if !validWikiMarkdown(body.Markdown) || !fullMergeHash(body.ExpectedRevision, 64) {
		fail(w, r, http.StatusUnprocessableEntity, "enter a wiki page of at most 256 KiB and provide its exact revision")
		return
	}
	if body.CreateOnly && strings.EqualFold(page, wikiHomeFile) {
		fail(w, r, http.StatusUnprocessableEntity, "choose a new page path other than Home.md")
		return
	}
	revision, err := s.publishWikiPage(r.Context(), id, actor, strings.ToLower(body.ExpectedRevision), page, body.Markdown, body.CreateOnly)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	status := http.StatusOK
	if body.CreateOnly {
		status = http.StatusCreated
	}
	writeJSON(w, status, struct {
		Revision string `json:"revision"`
	}{revision})
}

func (s *Server) editableWiki(ctx context.Context, id, actor string) (repositorywiki.Binding, error) {
	var binding repositorywiki.Binding
	parent, err := s.repositoryForView(ctx, id, actor)
	if err != nil {
		return binding, err
	}
	if parent.Archived {
		return binding, &apiError{http.StatusConflict, "the parent repository is archived"}
	}
	allowed, err := s.hasRepositoryPermission(ctx, parent, actor, permPushRepository)
	if err != nil {
		return binding, err
	}
	if !allowed {
		return binding, &apiError{http.StatusForbidden, "repository write access is required to edit the wiki"}
	}
	err = s.orm.WithContext(ctx).Where("repository_id=? AND state=?", id, repositorywiki.StateActive).Take(&binding).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return binding, &apiError{http.StatusNotFound, "wiki is not active"}
	}
	return binding, err
}

// wikiPosition reads just the native branch metadata for the verified child.
// This is shared by page reads and the optimistic concurrency check on edits.
func (s *Server) wikiPosition(ctx context.Context, binding repositorywiki.Binding, workspace, token string) (branch, tip string, err error) {
	if id, ok := s.workspaceLoreID(ctx, workspace); !ok || id != binding.LoreID {
		return "", "", errors.New("wiki workspace does not match its native identity")
	}
	info, err := s.runMirrorLore(ctx, workspace, token, false, "repository", "info", "--remote")
	if err != nil {
		return "", "", err
	}
	branch = readDefaultBranch(info)
	if !fullMergeHash(branch, 32) {
		return "", "", errors.New("native wiki default branch is unavailable")
	}
	tip, err = s.mirrorBranchTip(ctx, workspace, token, branch)
	return branch, tip, err
}

func (s *Server) checkWikiPageFile(ctx context.Context, workspace, token, loreID, revision, page string) error {
	events, err := s.runMirrorLore(ctx, workspace, token, false, "--remote", "repository", "dump", "--max-depth", "1", "--path", page, "--revision", revision)
	if err != nil {
		return &apiError{http.StatusNotFound, "wiki page not found at this revision"}
	}
	var found, verified, ended bool
	missing := &apiError{http.StatusNotFound, "wiki page not found at this revision"}
	for _, event := range events {
		switch event.TagName {
		case "repositoryDumpBegin":
			var pin struct{ Repository, Revision string }
			if verified || json.Unmarshal(event.Data, &pin) != nil || pin.Repository != loreID || pin.Revision != revision {
				return missing
			}
			verified = true
		case "repositoryStateDumpNode":
			var item struct {
				loreDumpNode
				Size *uint64
			}
			// Stock Lore reports just the basename when --path selects
			// one file. Only accept a single node from that exact query.
			if !verified || ended || found || json.Unmarshal(event.Data, &item) != nil ||
				strings.TrimSuffix(item.Name, "/") != path.Base(page) {
				return missing
			}
			if !strings.HasPrefix(item.TypeData, "addr ") || item.Name != path.Base(page) ||
				item.Size == nil || item.Flags&^uint32(0x5) != 0 || item.Mode > 0x1fff {
				return &apiError{http.StatusUnsupportedMediaType, "wiki page is not a regular file"}
			}
			if *item.Size > maxWikiHomeBytes {
				return &apiError{http.StatusRequestEntityTooLarge, "wiki page exceeds the 256 KiB web limit"}
			}
			found = true
		case "repositoryDumpEnd":
			ended = verified
		}
	}
	if found && ended {
		return nil
	}
	return missing
}

func (s *Server) publishWikiPage(ctx context.Context, id, actor, expected, page, markdown string, create bool) (string, error) {
	unavailable := func(message string) (string, error) { return "", &apiError{http.StatusBadGateway, message} }
	stale := func() (string, error) {
		return "", &apiError{http.StatusConflict, "the wiki changed; refresh it before applying your draft"}
	}
	binding, err := s.editableWiki(ctx, id, actor)
	if err != nil {
		return "", err
	}
	workspace, err := s.workspacePath(binding.StorageID)
	if err != nil {
		return unavailable("wiki workspace is unavailable")
	}
	token, err := s.accessToken(ctx, actor)
	if err != nil {
		return unavailable("native wiki credential is unavailable")
	}
	branch, tip, err := s.wikiPosition(ctx, binding, workspace, token)
	if err != nil {
		return unavailable("could not verify the native wiki revision")
	}
	if tip != expected {
		return stale()
	}
	if create {
		if err := s.checkWikiPageVacancy(ctx, workspace, token, binding.LoreID, expected, page); err != nil {
			return "", err
		}
	} else if err := s.checkWikiPageFile(ctx, workspace, token, binding.LoreID, expected, page); err != nil {
		return "", err
	}

	scratch, err := os.MkdirTemp(filepath.Dir(workspace), ".wiki-edit-")
	if err != nil {
		return unavailable("could not open a private wiki checkout")
	}
	defer os.RemoveAll(scratch)
	view := filepath.Join(scratch, "page.view")
	// Keep attachments and other pages out of the working tree. The stock
	// native client preserves excluded tracked paths on an explicit stage.
	if err := os.WriteFile(view, []byte("**\n!/"+page+"\n"), 0o600); err != nil {
		return unavailable("could not prepare the wiki checkout")
	}
	checkout := filepath.Join(scratch, "checkout")
	err = s.runMirrorTransfer(ctx, scratch, token, "--cache", "clone", "--view", view, "--revision", branch+"@"+tip, s.remote+"/"+binding.RemoteName, checkout)
	if err != nil {
		return unavailable("could not clone the pinned native wiki revision")
	}
	child := &repository{LoreRepositoryID: &binding.LoreID}
	before, err := s.mergeLore(ctx, checkout, "", true, "branch", "list")
	if err != nil || !mergeCloneMatches(checkout, child) || !hasMergeBranch(before, branch, tip) {
		return unavailable("the isolated checkout does not match the pinned wiki")
	}
	changed, err := writeWikiDraft(checkout, page, markdown, create)
	if err != nil {
		return "", err
	}
	if !changed {
		return tip, nil
	}
	title := "Update wiki "
	if create {
		title = "Create wiki "
	}
	if err := s.stageWebCommitPaths(ctx, checkout, []string{page}); err != nil {
		return unavailable("could not stage the wiki page")
	}
	events, err := s.runLore(ctx, checkout, true, "commit", title+page)
	if err != nil {
		return unavailable("could not commit the wiki page")
	}
	var candidate string
	for _, event := range events {
		if event.TagName != "revisionCommitRevision" {
			continue
		}
		var row struct{ Repository, Branch, Revision, Parent, ParentOther string }
		if json.Unmarshal(event.Data, &row) == nil && row.Repository == binding.LoreID && row.Branch == branch &&
			row.Parent == tip && row.ParentOther == emptyLoreRevision && fullMergeHash(row.Revision, 64) {
			candidate = row.Revision
			break
		}
	}
	if candidate == "" {
		return unavailable("could not verify the wiki commit")
	}

	current, err := s.editableWiki(ctx, id, actor)
	if err != nil {
		return "", err
	}
	if current.LoreID != binding.LoreID {
		return stale()
	}
	token, err = s.accessToken(ctx, actor)
	if err != nil {
		return unavailable("native wiki credential is unavailable")
	}
	currentBranch, currentTip, err := s.wikiPosition(ctx, current, workspace, token)
	if err != nil {
		return unavailable("could not recheck the native wiki revision")
	}
	if currentBranch != branch || currentTip != tip {
		return stale()
	}
	// Unforced native push never overwrites a concurrent update. If its
	// response is lost, accept only the exact candidate on the server.
	_ = s.runMirrorTransfer(ctx, checkout, token, "push", branch)
	actual, err := s.mirrorBranchTip(ctx, checkout, token, branch)
	if err != nil {
		return unavailable("could not confirm the wiki update; refresh to check the latest revision")
	}
	if actual != candidate {
		if actual != tip {
			return stale()
		}
		return unavailable("Lore did not accept the wiki update; check native branch protection")
	}
	action := "edit_wiki_page"
	if create {
		action = "create_wiki_page"
	} else if page == wikiHomeFile {
		action = "edit_wiki_home"
	}
	if err := appendRepositoryAudit(s.orm.WithContext(ctx), actor, id, action); err != nil {
		log.Print("sourcelab: unable to record a published wiki change in repository audit")
	}
	return candidate, nil
}

// writeWikiDraft resolves only the checked literal path inside a newly
// allocated sparse checkout. Do not follow existing filesystem links.
func writeWikiDraft(checkout, page, markdown string, create bool) (bool, error) {
	unavailable := func(message string) (bool, error) { return false, &apiError{http.StatusBadGateway, message} }
	target := checkout
	parts := strings.Split(page, "/")
	for _, segment := range parts[:len(parts)-1] {
		target = filepath.Join(target, segment)
		if create {
			if err := os.Mkdir(target, 0o755); err != nil && !errors.Is(err, os.ErrExist) {
				return unavailable("could not create the directory for the new wiki page")
			}
		}
		if stat, err := os.Lstat(target); err != nil || !stat.IsDir() {
			return unavailable("could not verify the wiki page directory in the isolated checkout")
		}
	}
	target = filepath.Join(target, parts[len(parts)-1])
	if create {
		file, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, os.ErrExist) {
			return false, occupiedWikiPage()
		}
		if err != nil {
			return unavailable("could not create the wiki draft")
		}
		_, err = io.WriteString(file, markdown)
		if errors.Join(err, file.Close()) != nil {
			return unavailable("could not write the new wiki draft")
		}
		return true, nil
	}
	stat, err := os.Lstat(target)
	if err != nil || !stat.Mode().IsRegular() || stat.Size() > maxWikiHomeBytes {
		return unavailable("could not verify the wiki page in the isolated checkout")
	}
	previous, err := os.ReadFile(target)
	if err != nil || !utf8.Valid(previous) || bytes.IndexByte(previous, 0) >= 0 {
		return unavailable("could not read the existing UTF-8 wiki page")
	}
	if string(previous) == markdown {
		return false, nil
	}
	if err := persistfile.Replace(target, []byte(markdown), stat.Mode().Perm()); err != nil {
		return unavailable("could not write the draft")
	}
	return true, nil
}
