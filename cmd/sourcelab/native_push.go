package main

import (
	"context"
	"fmt"
	"io"

	"github.com/Open-VCS/SourceLab/internal/loreserver"
	"github.com/Open-VCS/SourceLab/internal/nativepush"
)

// Prepare the local listener before the stock child starts. An unsupported
// platform or unavailable FIFO degrades to the regular pollers, never an open
// network endpoint. An explicitly selected older daemon gets no new TOML.
func managedPostPush(ctx context.Context, cfg *loreserver.Config, readOnly bool, warnings io.Writer, notify func(context.Context, string, string)) *nativepush.Receiver {
	if readOnly || (cfg.ExpectedVersion != "" && cfg.ExpectedVersion != loreserver.DefaultExpectedVersion) {
		return nil
	}
	r, err := nativepush.Listen(ctx, notify)
	if err == nil {
		if err = cfg.EnableNativePush(r); err == nil {
			return r
		}
		r.Close()
	}
	fmt.Fprintln(warnings, "sourcelab: native post-push notifications unavailable; repository views and workers will continue polling")
	return nil
}
