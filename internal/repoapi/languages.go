package repoapi

import (
	"container/list"
	"context"
	"net/http"
	"path"
	"slices"
	"strings"
	"sync"
	"time"
)

const languageCacheCapacity = 128
const maxNamedLanguages = 6

// One best-effort metadata scan at a time, independent of normal browse reads.
var repositoryLanguageSlot = make(chan struct{}, 1)

type languageBytes struct {
	Name  string `json:"name"`
	Bytes uint64 `json:"bytes"`
}

type repositoryLanguages struct {
	Revision string          `json:"revision"`
	Bytes    uint64          `json:"bytes"`
	Groups   []languageBytes `json:"groups"`
}

type languageCacheKey struct{ storageID, revision string }
type languageCacheEntry struct {
	key    languageCacheKey
	result repositoryLanguages
}

type languageCache struct {
	mu    sync.Mutex
	order list.List
	items map[languageCacheKey]*list.Element
}

func (c *languageCache) get(key languageCacheKey) (repositoryLanguages, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if node := c.items[key]; node != nil {
		c.order.MoveToFront(node)
		return node.Value.(languageCacheEntry).result, true
	}
	return repositoryLanguages{}, false
}

func (c *languageCache) put(key languageCacheKey, result repositoryLanguages) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if node := c.items[key]; node != nil {
		c.order.MoveToFront(node)
		return
	}
	if c.items == nil {
		c.items = make(map[languageCacheKey]*list.Element)
	}
	c.items[key] = c.order.PushFront(languageCacheEntry{key, result})
	if c.order.Len() > languageCacheCapacity {
		last := c.order.Back()
		delete(c.items, last.Value.(languageCacheEntry).key)
		c.order.Remove(last)
	}
}

// Filename-based, not content detection. Files with unknown/non-code
// extensions (including binary assets and prose) are outside the denominator.
var languageExtensions = map[string]string{
	".go": "Go", ".rs": "Rust", ".py": "Python", ".pyw": "Python",
	".svelte": "Svelte", ".vue": "Vue", ".astro": "Astro",
	".ts": "TypeScript", ".tsx": "TypeScript", ".mts": "TypeScript", ".cts": "TypeScript",
	".js": "JavaScript", ".jsx": "JavaScript", ".mjs": "JavaScript", ".cjs": "JavaScript",
	".html": "HTML", ".htm": "HTML", ".css": "CSS", ".scss": "SCSS", ".sass": "Sass", ".less": "Less",
	".c": "C", ".cc": "C++", ".cpp": "C++", ".cxx": "C++", ".hh": "C++", ".hpp": "C++", ".hxx": "C++",
	".m": "Objective-C", ".mm": "Objective-C++", ".cs": "C#", ".java": "Java",
	".kt": "Kotlin", ".kts": "Kotlin", ".swift": "Swift", ".scala": "Scala",
	".rb": "Ruby", ".php": "PHP", ".lua": "Lua", ".gd": "GDScript",
	".dart": "Dart", ".pl": "Perl", ".ex": "Elixir", ".exs": "Elixir",
	".erl": "Erlang", ".hs": "Haskell", ".clj": "Clojure", ".cljs": "Clojure",
	".sh": "Shell", ".bash": "Shell", ".zsh": "Shell", ".fish": "Fish", ".ps1": "PowerShell",
	".sql": "SQL", ".zig": "Zig", ".fs": "F#", ".fsx": "F#", ".r": "R",
	".hlsl": "HLSL", ".glsl": "GLSL", ".vert": "GLSL", ".frag": "GLSL",
	".wgsl": "WGSL", ".cmake": "CMake", ".dockerfile": "Dockerfile",
}

func trackedLanguage(name string) string {
	base := strings.ToLower(path.Base(name))
	switch base {
	case "dockerfile", "containerfile":
		return "Dockerfile"
	case "makefile", "gnumakefile":
		return "Makefile"
	case "cmakelists.txt":
		return "CMake"
	}
	return languageExtensions[path.Ext(base)]
}

func summarizeLanguages(events []loreEvent, revision string) (repositoryLanguages, error) {
	return aggregateLanguages(revision, func(visit func(string, uint64) error) error {
		_, err := walkTrackedFiles(events, revision, visit)
		return err
	})
}

func aggregateLanguages(revision string, walk func(func(string, uint64) error) error) (repositoryLanguages, error) {
	result := repositoryLanguages{Revision: revision, Groups: []languageBytes{}}
	counts := make(map[string]uint64)
	err := walk(func(name string, size uint64) error {
		language := trackedLanguage(name)
		if size == 0 || language == "" {
			return nil
		}
		if size > maxTrackedBytes-result.Bytes {
			return errTrackedTree
		}
		counts[language] += size
		result.Bytes += size
		return nil
	})
	if err != nil {
		return repositoryLanguages{}, err
	}
	for language, bytes := range counts {
		result.Groups = append(result.Groups, languageBytes{language, bytes})
	}
	slices.SortFunc(result.Groups, func(a, b languageBytes) int {
		switch {
		case a.Bytes > b.Bytes:
			return -1
		case a.Bytes < b.Bytes:
			return 1
		default:
			return strings.Compare(a.Name, b.Name)
		}
	})
	if len(result.Groups) > maxNamedLanguages {
		other := languageBytes{Name: "Other"}
		for _, group := range result.Groups[maxNamedLanguages:] {
			other.Bytes += group.Bytes
		}
		result.Groups = append(result.Groups[:maxNamedLanguages], other)
	}
	return result, nil
}

func (s *Server) getRepositoryLanguages(w http.ResponseWriter, r *http.Request) {
	user, repo, ok := s.workbenchRepo(w, r)
	if !ok || !s.requireLore(w, r) {
		return
	}
	if view, ok := s.publicCodeHTTP(w, r, user, repo); !ok {
		return
	} else if view != nil {
		s.servePublicLanguages(w, r, user, view)
		return
	}
	revision := strings.ToLower(r.URL.Query().Get("revision"))
	if !fullMergeHash(revision, 64) {
		fail(w, r, http.StatusUnprocessableEntity, "an immutable revision is required")
		return
	}
	if repo.ProvisioningState != "active" {
		fail(w, r, http.StatusConflict, "Repository provisioning is not complete.")
		return
	}
	key := languageCacheKey{repo.StorageID, revision}
	if result, ok := s.languageCache.get(key); ok {
		writeJSON(w, http.StatusOK, result)
		return
	}
	select {
	case repositoryLanguageSlot <- struct{}{}:
		defer func() { <-repositoryLanguageSlot }()
	default:
		fail(w, r, http.StatusServiceUnavailable, "Language scans are busy. Try again shortly.")
		return
	}
	if result, ok := s.languageCache.get(key); ok {
		writeJSON(w, http.StatusOK, result)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	workspace, err := s.repositoryWorkspace(ctx, repo)
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "Repository storage is unavailable.")
		return
	}
	// Never start a sync or materialize files. Prefer already cached Lore
	// metadata; an older revision may require a metadata-only remote read.
	args := []string{"repository", "dump", "--revision", revision}
	events, err := s.runLoreLimited(ctx, workspace, user, true, args...)
	if err != nil && s.remote != "" && ctx.Err() == nil {
		events, err = s.runLoreLimited(ctx, workspace, user, false, append([]string{"--remote"}, args...)...)
	}
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "Unable to read the pinned Lore tree within the scan limit.")
		return
	}
	result, err := summarizeLanguages(events, revision)
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, err.Error())
		return
	}
	s.languageCache.put(key, result)
	writeJSON(w, http.StatusOK, result)
}
