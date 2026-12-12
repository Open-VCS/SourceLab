package main

import (
	"context"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/loreauth"
)

type fixedCheckoutLookup struct {
	repo string
}

func (f fixedCheckoutLookup) FindRunnerCheckout(_ context.Context, lease string) (loreauth.RunnerCheckoutGrant, bool, error) {
	return loreauth.RunnerCheckoutGrant{Lease: lease, RepositoryID: f.repo}, true, nil
}

func TestRunnerCheckoutServiceWaitsForScheduler(t *testing.T) {
	var resolver runnerCheckoutResolver
	resolver.bind(nil)
	if _, found, err := resolver.FindRunnerCheckout(t.Context(), "lease"); found || err != nil {
		t.Fatalf("native auth must fail closed before scheduler is bound: found=%t, err=%v", found, err)
	}
	resolver.bind(fixedCheckoutLookup{"configured-repo"})
	resolver.bind(fixedCheckoutLookup{"unrequested-replacement"})
	grant, found, err := resolver.FindRunnerCheckout(t.Context(), "lease")
	if !found || err != nil || grant.Lease != "lease" || grant.RepositoryID != "configured-repo" {
		t.Fatalf("native auth must use the initially bound scheduler: %+v, found=%t, err=%v", grant, found, err)
	}
}
