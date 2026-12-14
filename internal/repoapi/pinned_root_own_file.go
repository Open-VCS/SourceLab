package repoapi

import (
	"encoding/json"
	"errors"
	"strings"
)

var errPinnedRootUnverified = errors.New("pinned repository root could not be verified")

// pinnedRootOwnFile only reports absence after a complete successful native
// metadata dump of the exact repository and revision. Present candidates
// must be bounded regular files, not directories, links, or duplicate nodes.
func pinnedRootOwnFile(events []loreEvent, repository, revision, filename string, maxBytes int64) (size int64, present bool, err error) {
	began, ended, complete := false, false, false
	for _, e := range events {
		switch e.TagName {
		case "repositoryDumpBegin":
			var pin struct{ Repository, Revision string }
			if began || ended || json.Unmarshal(e.Data, &pin) != nil ||
				!strings.EqualFold(pin.Repository, repository) || !strings.EqualFold(pin.Revision, revision) {
				return 0, false, errPinnedRootUnverified
			}
			began = true
		case "repositoryStateDumpNode":
			var node struct {
				Name, TypeData string
				Mode, Flags    uint32
				Size           *int64
			}
			if !began || ended || json.Unmarshal(e.Data, &node) != nil || node.Name == "" {
				return 0, false, errPinnedRootUnverified
			}
			if strings.TrimSuffix(node.Name, "/") != filename {
				continue
			}
			if present || node.Name != filename || node.Flags&^uint32(0x5) != 0 || node.Mode > 0x1fff ||
				node.Size == nil || *node.Size < 0 || *node.Size > maxBytes || !strings.HasPrefix(node.TypeData, "addr ") {
				return 0, false, errPinnedRootUnverified
			}
			size, present = *node.Size, true
		case "repositoryDumpEnd":
			if !began || ended {
				return 0, false, errPinnedRootUnverified
			}
			ended = true
		case "complete":
			if !ended || complete || !successfulCodeOwnerLoreEvent(e.Data) {
				return 0, false, errPinnedRootUnverified
			}
			complete = true
		}
	}
	if !complete {
		return 0, false, errPinnedRootUnverified
	}
	return size, present, nil
}
