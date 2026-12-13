package repoapi

import (
	"context"
	"encoding/json"
	"net/http"
	"path"
	"strings"
)

// checkWikiFile verifies the exact native path, repository and revision
// before asking Lore to materialise the file in a private checkout.
func (s *Server) checkWikiFile(ctx context.Context, workspace, token, loreID, revision, name, kind string, maxSize uint64, budget string) (uint64, error) {
	events, err := s.runMirrorLore(ctx, workspace, token, false, "--remote", "repository", "dump", "--max-depth", "1", "--path", name, "--revision", revision)
	if err != nil {
		return 0, &apiError{http.StatusNotFound, "wiki " + kind + " not found at this revision"}
	}
	var found, verified, ended bool
	var size uint64
	missing := &apiError{http.StatusNotFound, "wiki " + kind + " not found at this revision"}
	for _, event := range events {
		switch event.TagName {
		case "repositoryDumpBegin":
			var pin struct{ Repository, Revision string }
			if verified || json.Unmarshal(event.Data, &pin) != nil || pin.Repository != loreID || pin.Revision != revision {
				return 0, missing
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
				strings.TrimSuffix(item.Name, "/") != path.Base(name) {
				return 0, missing
			}
			if !strings.HasPrefix(item.TypeData, "addr ") || item.Name != path.Base(name) ||
				item.Size == nil || item.Flags&^uint32(0x5) != 0 || item.Mode > 0x1fff {
				return 0, &apiError{http.StatusUnsupportedMediaType, "wiki " + kind + " is not a regular file"}
			}
			if *item.Size > maxSize {
				return 0, &apiError{http.StatusRequestEntityTooLarge, "wiki " + kind + " exceeds the " + budget + " web limit"}
			}
			found, size = true, *item.Size
		case "repositoryDumpEnd":
			if !verified || ended {
				return 0, missing
			}
			ended = true
		}
	}
	if found && ended {
		return size, nil
	}
	return 0, missing
}
