package repoapi

import (
	"encoding/json"
	"errors"
	"strings"
)

var errTrackedTree = errors.New("unable to verify the pinned Lore tree")

// walkTrackedFiles verifies the complete pinned metadata stream and visits
// ordinary repository-local files only, without loading file contents.
func walkTrackedFiles(events []loreEvent, revision string, visit func(string, uint64) error) (excluded int, err error) {
	seen := make(map[string]bool)
	begin, end := false, false
	for _, event := range events {
		switch event.TagName {
		case "repositoryDumpBegin":
			var row struct{ Revision string }
			if begin || end || json.Unmarshal(event.Data, &row) != nil || !strings.EqualFold(row.Revision, revision) {
				return excluded, errTrackedTree
			}
			begin = true
		case "repositoryStateDumpNode":
			var row struct {
				Name, TypeData string
				Size           *uint64
				Flags, Mode    uint32
			}
			if !begin || end || json.Unmarshal(event.Data, &row) != nil {
				return excluded, errTrackedTree
			}
			name := strings.TrimSuffix(row.Name, "/")
			// These paths are only labels, never read or written on disk.
			if !validRepositoryPath(name) || seen[name] {
				return excluded, errTrackedTree
			}
			seen[name] = true
			mode := row.Mode & 0o170000
			if row.Flags&2 != 0 || mode == 0o120000 {
				excluded++
				continue
			}
			if strings.HasPrefix(row.TypeData, "child ") {
				continue
			}
			if !strings.HasPrefix(row.TypeData, "addr ") || mode != 0 && mode != 0o100000 || row.Size == nil {
				// Do not present unknown Lore nodes or missing byte metadata as
				// an exact total. Only explicitly defined link types are skipped.
				return excluded, errTrackedTree
			}
			if err := visit(name, *row.Size); err != nil {
				return excluded, err
			}
		case "repositoryDumpEnd":
			if !begin || end {
				return excluded, errTrackedTree
			}
			end = true
		}
	}
	if !begin || !end {
		return excluded, errTrackedTree
	}
	return excluded, nil
}
