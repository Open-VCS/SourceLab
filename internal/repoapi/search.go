package repoapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
)

const (
	defaultRepositorySearchLimit = 20
	maxRepositorySearchLimit     = 50
	maxRepositorySearchQuery     = 100
	maxRepositorySearchOffset    = 500
)

// searchRepositories handles repository metadata search. It matches the query
// against repository slugs, descriptions, and owner usernames, then applies
// the same visibility rules as the repository listing endpoints: anonymous and
// unauthorised callers only see public, active repositories, while owners,
// collaborators, and teamNamespace members may also see private repositories.
//
// Results use the repository DTO, so storage identifiers and workspace paths
// never reach clients.
func (s *Server) searchRepositories(w http.ResponseWriter, r *http.Request) {
	callerID, ok := s.caller(w, r, false)
	if !ok {
		return
	}

	query := strings.TrimSpace(r.URL.Query().Get("q"))
	publicOnly := r.URL.Query().Get("scope") == "public"
	if query == "" && !publicOnly {
		writeJSON(w, http.StatusOK, []repositoryResponse{})
		return
	}
	if len(query) > maxRepositorySearchQuery {
		query = query[:maxRepositorySearchQuery]
		// A byte-wise truncation can split a multi-byte rune; drop any
		// trailing invalid fragment by clamping to the last valid rune.
		query = strings.ToValidUTF8(query, "")
	}

	limit, err := parseSearchBound(r.URL.Query().Get("limit"), defaultRepositorySearchLimit, 1, maxRepositorySearchLimit)
	if err != nil {
		fail(w, r, http.StatusUnprocessableEntity, "invalid limit")
		return
	}
	offset, err := parseSearchBound(r.URL.Query().Get("offset"), 0, 0, maxRepositorySearchOffset)
	if err != nil {
		fail(w, r, http.StatusUnprocessableEntity, "invalid offset")
		return
	}

	// Fetch enough rows that permission filtering can still fill the requested
	// page. The cap bounds work for large result sets.
	fetchLimit := limit + offset
	if fetchLimit > maxRepositorySearchLimit+maxRepositorySearchOffset {
		fetchLimit = maxRepositorySearchLimit + maxRepositorySearchOffset
	}

	repos, err := s.searchRepositoriesByMetadata(r.Context(), query, fetchLimit, publicOnly)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}

	responses := make([]repositoryResponse, 0, limit)
	skipped := 0
	for i := range repos {
		readable, err := s.repositoryReadableBy(r.Context(), &repos[i], callerID)
		if err != nil {
			api := normalizeError(err)
			fail(w, r, api.status, api.message)
			return
		}
		if !readable {
			// Conceal private repositories and internal recovery states exactly
			// like the listing and by-path endpoints.
			continue
		}
		if skipped < offset {
			skipped++
			continue
		}
		if len(responses) == limit {
			break
		}
		owner, err := s.repositoryRouteNamespace(r.Context(), &repos[i])
		if err != nil {
			api := normalizeError(err)
			fail(w, r, api.status, api.message)
			return
		}
		responses = append(responses, s.repositoryResponseFor(&repos[i], owner))
	}
	writeJSON(w, http.StatusOK, responses)
}

// parseSearchBound parses an optional integer query parameter. The empty value
// yields fallback; out-of-range values are clamped rather than rejected so
// clients always receive a bounded page.
func parseSearchBound(raw string, fallback, min, max int) (int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < min {
		return 0, errInvalidSearchBound
	}
	if value > max {
		return max, nil
	}
	return value, nil
}

var errInvalidSearchBound = errors.New("invalid search bound")
