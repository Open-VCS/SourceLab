package repoapi

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"strings"
	"sync"
)

type reviewFilesKey struct{ repository, base, head string }

type reviewFilesEntry struct {
	key   reviewFilesKey
	paths map[[32]byte]struct{}
}

// Only immutable path identities are cached. Every lookup still rechecks
// repository access, and the write endpoint checks current pull request pins.
type reviewFilesCache struct {
	mu      sync.Mutex
	entries []reviewFilesEntry
}

const reviewFilesCacheEntries = 4
const reviewFilesCachePaths = 32768

func (c *reviewFilesCache) add(key reviewFilesKey, paths []string) {
	if len(paths) > reviewFilesCachePaths {
		return
	}
	set := make(map[[32]byte]struct{}, len(paths))
	for _, path := range paths {
		set[sha256.Sum256([]byte(path))] = struct{}{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, entry := range c.entries {
		if entry.key == key {
			c.entries[i].paths = set
			return
		}
	}
	if len(c.entries) >= reviewFilesCacheEntries {
		c.entries = c.entries[1:]
	}
	c.entries = append(c.entries, reviewFilesEntry{key, set})
}

func (c *reviewFilesCache) contains(key reviewFilesKey, path string) (found, cached bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, entry := range c.entries {
		if entry.key == key {
			_, found = entry.paths[sha256.Sum256([]byte(path))]
			return found, true
		}
	}
	return false, false
}

// VerifyReviewFile confirms a changed text or binary file in the exact
// comparison, without fetching file contents or trusting a caller's path list.
func (s *Server) VerifyReviewFile(ctx context.Context, user, repository, base, head, path string) (bool, error) {
	if user == "" || !isUUID(repository) || !fullMergeHash(base, 64) || !fullMergeHash(head, 64) || base == head ||
		path == "" || len(path) > 4096 || strings.ContainsRune(path, 0) {
		return false, nil
	}
	repo, err := s.repositoryForView(ctx, repository, user)
	if err != nil {
		return false, err
	}
	key := reviewFilesKey{repository, base, head}
	if found, cached := s.reviewFiles.contains(key, path); cached {
		return found, nil
	}
	workspace, err := s.repositoryWorkspace(ctx, repo)
	if err != nil {
		return false, err
	}
	s.syncFromRemote(ctx, workspace, user)
	events, err := s.diffEvents(ctx, workspace, user, base, head)
	if err != nil {
		return false, err
	}
	found := false
	paths := make([]string, 0, min(len(events), reviewFilesCachePaths+1))
	for _, event := range events {
		if event.TagName != "fileDiff" {
			continue
		}
		var file loreFileDiff
		if json.Unmarshal(event.Data, &file) == nil && file.Path != "" {
			found = found || file.Path == path
			if len(paths) <= reviewFilesCachePaths {
				paths = append(paths, file.Path)
			}
		}
	}
	s.reviewFiles.add(key, paths)
	return found, nil
}
