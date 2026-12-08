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

func VerifyLocalLoreMergeTree(ctx context.Context, binary, dir, revision string, env []string) error {
	_, err := inspectLoreMergeTree(ctx, binary, dir, revision, env, true)
	return err
}

func inspectLoreMergeTree(ctx context.Context, binary, dir, revision string, env []string, offline bool) (LoreMergeTreeUsage, error) {
	var usage LoreMergeTreeUsage
	var footprint uint64
	_, err := readLoreTree(ctx, binary, dir, revision, env, offline, func(node loreNode, directory bool) error {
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
	})
	return usage, err
}
