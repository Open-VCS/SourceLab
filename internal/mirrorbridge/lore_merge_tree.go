package mirrorbridge

import (
	"context"
	"errors"
	"math"
)

// LoreMergeTreeUsage describes validated regular-file payloads at a full pin.
// Unlike a file-size ceiling it lets web merges budget their actual filesystem.
type LoreMergeTreeUsage struct {
	Bytes, Entries uint64
}

func InspectRemoteLoreMergeTree(ctx context.Context, binary, dir, revision string, env []string) (LoreMergeTreeUsage, error) {
	return inspectLoreMergeTree(ctx, binary, dir, revision, env, false)
}

// InspectConflictEditorTree verifies one complete, pinned manifest once, bounds
// the editable files, and returns their modes in caller-supplied order.
func InspectConflictEditorTree(ctx context.Context, binary, dir, revision string, env []string, paths []string, limit uint64) (LoreMergeTreeUsage, []uint32, error) {
	pending := make(map[string]int, len(paths))
	for i, path := range paths {
		pending[path] = i
	}
	modes := make([]uint32, len(paths))
	usage, err := inspectLoreMergeTree(ctx, binary, dir, revision, env, false, func(n loreNode, directory bool) error {
		i, wanted := pending[n.Name]
		if !wanted {
			return nil
		}
		if directory || n.Size > limit {
			return ErrLoreManifestNode
		}
		modes[i] = n.Mode
		delete(pending, n.Name)
		return nil
	})
	if err == nil && len(pending) != 0 {
		err = ErrLoreManifestNode
	}
	return usage, modes, err
}

func VerifyLocalLoreMergeTree(ctx context.Context, binary, dir, revision string, env []string) error {
	_, err := inspectLoreMergeTree(ctx, binary, dir, revision, env, true)
	return err
}

func inspectLoreMergeTree(ctx context.Context, binary, dir, revision string, env []string, offline bool, visit ...func(loreNode, bool) error) (LoreMergeTreeUsage, error) {
	var usage LoreMergeTreeUsage
	var footprint uint64
	account := func(node loreNode, directory bool) error {
		usage.Entries++
		// Bound retained metadata separately from payload, including a
		// conservative allowance for maps and scanner/bookkeeping strings.
		footprint += uint64(len(node.Name)) + uint64(len(node.TypeData)) + 256
		if footprint > 128<<20 {
			return errors.New("native merge tree metadata exceeds the web operation budget")
		}
		if !directory {
			if node.Size > math.MaxInt64-usage.Bytes {
				return ErrLoreManifestNode
			}
			usage.Bytes += node.Size
		}
		return nil
	}
	_, err := readLoreTree(ctx, binary, dir, revision, env, offline, append([]func(loreNode, bool) error{account}, visit...)...)
	return usage, err
}
