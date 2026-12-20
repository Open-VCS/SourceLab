package repoapi

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
)

type loreEvent struct {
	TagName string          `json:"tagName"`
	Data    json.RawMessage `json:"data"`
}

type loreDumpNode struct {
	Name     string `json:"name"`
	Mode     uint32 `json:"mode"`
	Flags    uint32 `json:"flags"`
	TypeData string `json:"typeData"`
}

// The dump kind is independent of its display name. Since Lore 0.16 the
// diagnostic output gives repository-link names a trailing slash as well.
func (node loreDumpNode) isRepositoryLink() bool {
	return strings.HasPrefix(node.TypeData, "link ")
}

type loreHistoryEntry struct {
	Revision       string `json:"revision"`
	RevisionNumber uint64 `json:"revisionNumber"`
}

type loreMetadata struct {
	Key   string `json:"key"`
	Value struct {
		TagName string          `json:"tagName"`
		Data    json.RawMessage `json:"data"`
	} `json:"value"`
}

type loreCommitRevision struct {
	Revision string `json:"revision"`
}

func parseLoreEvents(stdout string) []loreEvent {
	var events []loreEvent
	for _, line := range strings.Split(stdout, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || !strings.HasPrefix(line, "{") {
			continue
		}
		var event loreEvent
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			continue
		}
		if event.TagName != "" {
			events = append(events, event)
		}
	}
	return events
}

// runLore executes a command with machine-readable output. The upstream CLI
// exposes --json as a hidden global flag, and it must precede the subcommand.
func (s *Server) runLore(ctx context.Context, dir string, offline bool, args ...string) ([]loreEvent, error) {
	if s.lore == nil {
		return nil, errLoreUnavailable
	}
	withJSON := make([]string, 0, len(args)+1)
	withJSON = append(withJSON, "--json")
	withJSON = append(withJSON, args...)
	stdout, err := s.lore.Run(ctx, dir, offline, withJSON...)
	if err != nil {
		return nil, err
	}
	return parseLoreEvents(stdout), nil
}

var errLoreUnavailable = errors.New("lore adapter is not configured")

func loreFailure(err error) *apiError {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return &apiError{status: 503, message: "lore repository is busy"}
	}
	return &apiError{status: 500, message: "lore error: " + err.Error()}
}

func isRevisionHash(value string) bool {
	if len(value) < 8 {
		return false
	}
	for _, char := range value {
		if !strings.ContainsRune("0123456789abcdefABCDEF", char) {
			return false
		}
	}
	return true
}
