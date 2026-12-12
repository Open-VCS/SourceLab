package repoapi

import (
	"errors"
	"math"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/mirrorbridge"
)

func TestOrdinaryMergeBudgetsAgainstDiskInsteadOfFixedAssetSize(t *testing.T) {
	uses := []mirrorbridge.LoreMergeTreeUsage{
		{Bytes: 700 << 20, Entries: 10},
		{Bytes: 900 << 20, Entries: 20},
	}
	got, err := mergeDiskBudget(uses)
	want := uint64(mergeDiskReserve + 2*(1600<<20) + 30*8192)
	if err != nil || got != want {
		t.Fatalf("large merge allocated %d instead of %d (%v)", got, want, err)
	}
	for _, use := range []mirrorbridge.LoreMergeTreeUsage{{Bytes: math.MaxUint64}, {Entries: math.MaxUint64}} {
		if _, err := mergeDiskBudget([]mirrorbridge.LoreMergeTreeUsage{use}); !errors.Is(err, errMergeDisk) {
			t.Fatalf("guard accepted overflow: %v", err)
		}
	}
	ctx, stop, err := guardMergeDisk(t.Context(), t.TempDir(), math.MaxUint64)
	if stop != nil {
		stop()
	}
	if !errors.Is(err, errMergeDisk) || ctx != nil {
		t.Fatalf("disk preflight accepted impossible capacity: %v", err)
	}
}
