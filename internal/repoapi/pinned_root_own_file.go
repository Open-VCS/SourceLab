package repoapi

import (
	"encoding/json"
	"errors"
	"strings"
)

var errPinnedRootUnverified = errors.New("pinned repository root could not be verified")

type pinnedRootNode struct {
	Name, TypeData string
	Mode, Flags    uint32
	Size           *int64
}

func (n pinnedRootNode) boundedRegularFile(maxBytes int64) bool {
	return n.Flags&^uint32(0x5) == 0 && n.Mode <= 0x1fff &&
		n.Size != nil && *n.Size >= 0 && *n.Size <= maxBytes && strings.HasPrefix(n.TypeData, "addr ")
}

// walkPinnedRoot verifies the complete metadata stream for the exact native
// repository and revision. A visitor must not publish results until it succeeds.
func walkPinnedRoot(events []loreEvent, repository, revision string, visit func(pinnedRootNode) error) error {
	began, ended, complete := false, false, false
	for _, e := range events {
		switch e.TagName {
		case "repositoryDumpBegin":
			var pin struct{ Repository, Revision string }
			if began || ended || json.Unmarshal(e.Data, &pin) != nil ||
				!strings.EqualFold(pin.Repository, repository) || !strings.EqualFold(pin.Revision, revision) {
				return errPinnedRootUnverified
			}
			began = true
		case "repositoryStateDumpNode":
			var node pinnedRootNode
			if !began || ended || json.Unmarshal(e.Data, &node) != nil || node.Name == "" {
				return errPinnedRootUnverified
			}
			if err := visit(node); err != nil {
				return err
			}
		case "repositoryDumpEnd":
			if !began || ended {
				return errPinnedRootUnverified
			}
			ended = true
		case "complete":
			if !ended || complete || !successfulCodeOwnerLoreEvent(e.Data) {
				return errPinnedRootUnverified
			}
			complete = true
		}
	}
	if !complete {
		return errPinnedRootUnverified
	}
	return nil
}

// pinnedRootOwnFile only reports absence after a complete successful native
// metadata dump of the exact repository and revision. Present candidates
// must be bounded regular files, not directories, links, or duplicate nodes.
func pinnedRootOwnFile(events []loreEvent, repository, revision, filename string, maxBytes int64) (size int64, present bool, err error) {
	err = walkPinnedRoot(events, repository, revision, func(node pinnedRootNode) error {
		if strings.TrimSuffix(node.Name, "/") != filename {
			return nil
		}
		if present || node.Name != filename || !node.boundedRegularFile(maxBytes) {
			return errPinnedRootUnverified
		}
		size, present = *node.Size, true
		return nil
	})
	if err != nil {
		return 0, false, err
	}
	return size, present, nil
}
