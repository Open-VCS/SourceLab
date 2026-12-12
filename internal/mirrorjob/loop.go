package mirrorjob

import (
	"context"
	"time"
)

// Run drains due work on a polling interval until VersionLab shuts down. It
// waits between database errors so a disconnected database cannot spin it.
func (r Runner) Run(ctx context.Context, onDatabaseError func(error)) {
	for ctx.Err() == nil {
		processed, err := r.ProcessDue(ctx)
		if err != nil && ctx.Err() == nil && onDatabaseError != nil {
			onDatabaseError(err)
		}
		if processed && err == nil {
			continue
		}
		select {
		case <-ctx.Done():
		case <-r.Wake:
		case <-time.After(15 * time.Second):
		}
	}
}
