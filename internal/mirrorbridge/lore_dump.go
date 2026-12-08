package mirrorbridge

import (
	"context"
	"encoding/json"
	"errors"
)

// WalkRemoteLoreDump reads the immutable manifest without aggregating stdout.
// The visitor must verify matching begin/end events and constrain metadata it
// retains before materializing any native repository paths.
func WalkRemoteLoreDump(ctx context.Context, binary, dir, pin string, env []string, visit func(string, json.RawMessage) error) error {
	var success bool
	err := walkLoreCLI(ctx, binary, dir, env, false, func(e event) error {
		if e.Tag == "complete" {
			success = confirmed([]event{e})
		}
		return visit(e.Tag, e.Data)
	}, "--no-block", "--remote", "repository", "dump", "--revision", pin)
	if err == nil && !success {
		return errors.New("native Lore manifest read did not complete")
	}
	return err
}
