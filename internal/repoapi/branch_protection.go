package repoapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Serialise web protection and archive writes to the same immutable native branch.
// Stock Lore has no protection compare-and-set for outside clients.
var branchProtectionWrites sync.Map

type branchProtectionInput struct {
	Revision          string `json:"revision"`
	Protected         *bool  `json:"protected"`
	ExpectedProtected *bool  `json:"expected_protected"`
	ConfirmUnprotect  bool   `json:"confirm_unprotect"`
}

func (s *Server) setWorkbenchBranchProtection(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	user, repo, ok := s.workbenchRepo(w, r)
	if !ok || !s.requireLore(w, r) {
		return
	}
	if user == "" {
		fail(w, r, http.StatusUnauthorized, "sign in to manage native branch protection")
		return
	}
	allowed, err := s.hasRepositoryPermission(r.Context(), repo, user, permAdministerRepository)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "unable to check repository permissions")
		return
	}
	if !allowed || s.remote == "" || repo.Archived || repo.ProvisioningState != "active" ||
		repo.LoreRepositoryID == nil || !validLoreRemoteName(repo.LoreRemoteName) {
		fail(w, r, http.StatusForbidden, "native branch protection requires an active Lore repository and repository administration permission")
		return
	}
	id := strings.ToLower(r.PathValue("branch_id"))
	var in branchProtectionInput
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	dec.DisallowUnknownFields()
	if !fullMergeHash(id, 32) || dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF ||
		!fullMergeHash(in.Revision, 64) || in.Protected == nil || in.ExpectedProtected == nil {
		fail(w, r, http.StatusUnprocessableEntity, "provide the native branch ID, displayed revision and expected protection setting")
		return
	}
	if !*in.Protected && !in.ConfirmUnprotect {
		fail(w, r, http.StatusUnprocessableEntity, "confirm that native branch protection should be removed")
		return
	}

	key := repo.ID + ":" + id
	if _, busy := branchProtectionWrites.LoadOrStore(key, true); busy {
		fail(w, r, http.StatusConflict, "another change is in progress for this branch; refresh before retrying")
		return
	}
	defer branchProtectionWrites.Delete(key)
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	dir, err := s.repositoryWorkspace(ctx, repo)
	if err != nil || !mergeCloneMatches(dir, repo) {
		fail(w, r, http.StatusConflict, "the managed Lore workspace could not be verified")
		return
	}
	token, err := s.accessToken(ctx, user)
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "native Lore credential unavailable")
		return
	}
	events, err := s.runMirrorLore(ctx, dir, token, false, "--remote", "branch", "info", id)
	branch, active := branchFromInfo(events, id)
	if err != nil || !active || !strings.EqualFold(branch.Revision, in.Revision) {
		fail(w, r, http.StatusConflict, "the native branch moved, was archived or could not be verified; refresh before retrying")
		return
	}
	readProtection := func() *bool {
		messages, err := s.runMirrorLore(ctx, dir, token, false, "--remote", "branch", "metadata", "get", "--branch", id)
		if err != nil {
			return nil
		}
		return verifiedBranchProtection(messages, id)
	}
	current := readProtection()
	if current == nil {
		fail(w, r, http.StatusServiceUnavailable, "native branch protection could not be verified")
		return
	}
	if *current != *in.ExpectedProtected {
		fail(w, r, http.StatusConflict, "native branch protection changed; refresh before retrying")
		return
	}
	if *current != *in.Protected {
		action := "protect"
		if !*in.Protected {
			action = "unprotect"
		}
		// Use only Lore's explicit branch protection operation, with the
		// caller credential. Never force, push a revision, or edit the DB.
		_, updateErr := s.runMirrorLore(ctx, dir, token, false, "--remote", "branch", action, id)
		current = readProtection()
		if current == nil {
			fail(w, r, http.StatusServiceUnavailable, "the native outcome could not be verified; refresh before retrying")
			return
		}
		if *current != *in.Protected {
			if updateErr != nil {
				fail(w, r, http.StatusConflict, "Lore did not accept the protection change; check native permissions and refresh")
			} else {
				fail(w, r, http.StatusConflict, "Lore did not retain the requested protection state; refresh before retrying")
			}
			return
		}
	}
	writeJSON(w, http.StatusOK, struct {
		Protected bool `json:"protected"`
	}{*current})
}
