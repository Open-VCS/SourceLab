package main

import (
	"context"
	"sync/atomic"

	"github.com/Open-VCS/VersionLab/internal/loreauth"
)

// runnerCheckoutResolver connects the native auth service, which starts
// first, to the same repository API scheduler that authorizes lease actions.
// No checkout credential is recognized before scheduler registration.
type runnerCheckoutResolver struct {
	active atomic.Pointer[runnerCheckoutLookup]
}

type runnerCheckoutLookup struct {
	delegate loreauth.RunnerCheckoutLookup
}

func (r *runnerCheckoutResolver) bind(lookup loreauth.RunnerCheckoutLookup) {
	if lookup != nil {
		r.active.CompareAndSwap(nil, &runnerCheckoutLookup{delegate: lookup})
	}
}

func (r *runnerCheckoutResolver) FindRunnerCheckout(ctx context.Context, lease string) (loreauth.RunnerCheckoutGrant, bool, error) {
	active := r.active.Load()
	if active == nil {
		return loreauth.RunnerCheckoutGrant{}, false, nil
	}
	return active.delegate.FindRunnerCheckout(ctx, lease)
}
