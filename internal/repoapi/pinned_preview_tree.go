package repoapi

import (
	"context"
	"encoding/json"
	"net/http"
	"path"
	"strings"
)

const maxPinnedPreviewDepth = 16

// Scoped dumps identify exact immutable tree nodes. Lore can resolve a
// filename under a link without mentioning that link in the leaf dump. Verify
// every parent from the outside in before requesting the file's leaf metadata.
func (s *Server) pinnedOwnTreeFileSize(ctx context.Context, dir, user string, repo *repository, name, revision string) (int64, error) {
	if repo.LoreRepositoryID == nil || !validLoreRepositoryID(*repo.LoreRepositoryID) {
		return 0, &apiError{http.StatusNotFound, "pinned preview repository could not be verified"}
	}
	if !validRepositoryPath(name) || !fullMergeHash(revision, 64) || strings.Count(name, "/") >= maxPinnedPreviewDepth {
		return 0, &apiError{http.StatusUnprocessableEntity, "preview requires an exact file path and revision"}
	}
	repoID := *repo.LoreRepositoryID
	parts := strings.Split(name, "/")
	for i := 1; i < len(parts); i++ {
		prefix := strings.Join(parts[:i], "/")
		if _, err := s.pinnedPreviewNode(ctx, dir, user, repoID, prefix, revision, true); err != nil {
			return 0, err
		}
	}
	return s.pinnedPreviewNode(ctx, dir, user, repoID, name, revision, false)
}

func (s *Server) pinnedPreviewNode(ctx context.Context, dir, user, repoID, name, revision string, directory bool) (int64, error) {
	args := []string{"repository", "dump", "--revision", revision, "--path=" + name, "--max-depth=1"}
	events, err := s.runLoreLimited(ctx, dir, user, true, args...)
	if err != nil && s.remote != "" && ctx.Err() == nil {
		events, err = s.runLoreLimited(ctx, dir, user, false, args...)
	}
	if err != nil {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		return 0, &apiError{http.StatusNotFound, "pinned preview file could not be read"}
	}
	return pinnedPreviewNodeSize(events, repoID, name, revision, directory)
}

func pinnedPreviewNodeSize(events []loreEvent, repoID, name, revision string, directory bool) (int64, error) {
	invalid := &apiError{http.StatusUnsupportedMediaType, "unable to verify the pinned preview file"}
	var began, ended, success bool
	var size *int64
	for _, event := range events {
		switch event.TagName {
		case "repositoryDumpBegin":
			var pin struct{ Repository, Revision string }
			if began || ended || json.Unmarshal(event.Data, &pin) != nil ||
				!strings.EqualFold(pin.Repository, repoID) || !strings.EqualFold(pin.Revision, revision) {
				return 0, invalid
			}
			began = true
		case "repositoryStateDumpNode":
			var node struct {
				Name, TypeData string
				Mode, Flags    uint32
				Size           *int64
			}
			if !began || ended || (!directory && size != nil) {
				return 0, invalid
			}
			if size != nil {
				// For a directory only the scoped starting node is relevant.
				continue
			}
			if json.Unmarshal(event.Data, &node) != nil || node.Size == nil || *node.Size < 0 || node.Mode > 0x1fff {
				return 0, invalid
			}
			shortName := path.Base(name)
			if directory {
				if node.Name != shortName+"/" || node.Flags != 0 || !strings.HasPrefix(node.TypeData, "child ") {
					return 0, &apiError{http.StatusNotFound, "pinned preview must be in the repository's own tree"}
				}
			} else if node.Name != shortName || node.Flags&^uint32(0x5) != 0 || !strings.HasPrefix(node.TypeData, "addr ") {
				return 0, invalid
			}
			size = node.Size
		case "repositoryDumpEnd":
			if !began || ended {
				return 0, invalid
			}
			ended = true
		case "complete":
			var complete struct{ Status *int }
			if success || !ended || json.Unmarshal(event.Data, &complete) != nil ||
				complete.Status == nil || *complete.Status != 0 {
				return 0, invalid
			}
			success = true
		}
	}
	if !success || size == nil {
		return 0, invalid
	}
	return *size, nil
}
