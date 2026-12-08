package mirrorbridge

import (
	"context"
	"errors"
)

// VerifyLoreSuggestionFile admits only a bounded ordinary file in an exact
// portable native tree. No paths from a linked repository can reach checkout.
func VerifyLoreSuggestionFile(ctx context.Context, binary, dir, rev, name string, limit uint64, env []string) error {
	tree, err := readLoreTree(ctx, binary, dir, rev, env, false)
	if err != nil {
		return err
	}
	for _, node := range tree.nodes {
		if node.Name == name && node.Size <= limit {
			return nil
		}
	}
	return errors.New("the pinned path is not a supported review text file")
}
