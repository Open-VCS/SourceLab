package repoapi

import (
	"context"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/repositorywiki"
)

const maxWikiAttachmentBytes = 16 << 20

func (s *Server) downloadWikiAttachment(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	actor, ok := s.caller(w, r, false)
	if !ok || !s.requireLore(w, r) {
		return
	}
	id := r.PathValue("repo_id")
	name, pin := r.URL.Query().Get("path"), strings.ToLower(r.URL.Query().Get("revision"))
	if !isUUID(id) || !validWikiLiteralPath(name) || strings.EqualFold(path.Ext(name), ".md") || !fullMergeHash(pin, 64) {
		fail(w, r, http.StatusUnprocessableEntity, "choose a literal wiki attachment path and its full revision")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	parent, err := s.repositoryForView(ctx, id, actor)
	if err != nil {
		problem := normalizeError(err)
		fail(w, r, problem.status, problem.message)
		return
	}
	var binding repositorywiki.Binding
	if err := s.orm.WithContext(ctx).Where("repository_id=? AND state=?", id, repositorywiki.StateActive).Take(&binding).Error; err != nil {
		fail(w, r, http.StatusNotFound, "wiki is not active")
		return
	}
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
	_, tip, err := s.wikiPosition(ctx, binding, workspace, token)
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "could not verify the native wiki revision")
		return
	}
	if pin != tip {
		fail(w, r, http.StatusConflict, "the wiki changed; refresh the page before downloading")
		return
	}
	size, err := s.checkWikiFile(ctx, workspace, token, binding.LoreID, pin, name, "attachment", maxWikiAttachmentBytes, "16 MiB")
	if err != nil {
		problem := normalizeError(err)
		fail(w, r, problem.status, problem.message)
		return
	}
	temp, err := s.fetchFileTemp(ctx, workspace, reader, name, pin)
	if err != nil {
		fail(w, r, http.StatusNotFound, "wiki attachment not found at this revision")
		return
	}
	defer temp.cleanup()
	info, err := os.Lstat(temp.path)
	if err != nil || !info.Mode().IsRegular() || info.Size() != int64(size) {
		fail(w, r, http.StatusUnsupportedMediaType, "could not verify the wiki attachment")
		return
	}
	file, err := os.Open(temp.path)
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "could not open the wiki attachment")
		return
	}
	defer file.Close()
	if _, err := s.recheckWikiRead(ctx, actor, binding); err != nil {
		problem := normalizeError(err)
		fail(w, r, problem.status, problem.message)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(name)}))
	w.Header().Set("Content-Length", strconv.FormatUint(size, 10))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = io.CopyN(w, file, int64(size))
	}
}
