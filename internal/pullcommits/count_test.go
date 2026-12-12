package pullcommits

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"testing"
)

func TestCountComparedWithLiteralAncestorSets(t *testing.T) {
	rng := rand.New(rand.NewPCG(26, 12))
	node := func(i int) string { return fmt.Sprintf("%02d", i) }
	const size = 20
	for sample := 0; sample < 250; sample++ {
		graph := make(map[string][]string)
		for i := 1; i < size; i++ {
			for _, p := range rng.Perm(i)[:rng.IntN(min(i, 2)+1)] {
				graph[node(i)] = append(graph[node(i)], node(p))
			}
		}
		reach := func(start string) map[string]bool {
			seen := map[string]bool{}
			var walk func(string)
			walk = func(pin string) {
				if seen[pin] {
					return
				}
				seen[pin] = true
				for _, parent := range graph[pin] {
					walk(parent)
				}
			}
			walk(start)
			return seen
		}
		for i := 0; i < 20; i++ {
			b, h := node(rng.IntN(size)), node(rng.IntN(size))
			base, head := reach(b), reach(h)
			var expected int64
			for pin := range head {
				if !base[pin] {
					expected++
				}
			}
			read := func(_ context.Context, pin string) ([]string, error) { return graph[pin], nil }
			actual, err := Count(t.Context(), b, h, 0, size, read)
			if err != nil || actual != expected {
				t.Fatalf("sample %d %s..%s got %d %v want %d", sample, b, h, actual, err, expected)
			}
			if expected > 1 {
				var limit *LimitError
				if _, err := Count(t.Context(), b, h, expected-1, size, read); !errors.As(err, &limit) {
					t.Fatalf("known oversized comparison admitted: %v", err)
				}
			}
		}
	}
}

func TestCountStopsAtVerifiedTargetAndNeverGuessesAcrossMissingHistory(t *testing.T) {
	ctx := t.Context()
	simple := func(_ context.Context, pin string) ([]string, error) {
		switch pin {
		case "head":
			return []string{"feature"}, nil
		case "feature":
			return []string{"base"}, nil
		default:
			t.Fatalf("unnecessary ancient history probe: %s", pin)
			return nil, nil
		}
	}
	if got, err := Count(ctx, "base", "head", 2, 2, simple); got != 2 || err != nil {
		t.Fatalf("did not accept proven simple ancestry: %d %v", got, err)
	}
	if _, err := Count(ctx, "base", "head", 1, 1, simple); !errors.Is(err, ErrUnverified) {
		t.Fatalf("insufficient budget guessed at ancestry: %v", err)
	}
	// The older second parent is not proven exclusive. If the target walk is
	// unavailable it might already contain that parent, so don't guess.
	dag := func(_ context.Context, pin string) ([]string, error) {
		switch pin {
		case "head":
			return []string{"base", "older"}, nil
		case "older":
			return nil, nil
		default:
			return nil, errors.New("target metadata unavailable")
		}
	}
	if _, err := Count(ctx, "base", "head", 2, 5, dag); !errors.Is(err, ErrUnverified) {
		t.Fatalf("missing target history did not fail closed: %v", err)
	}
}
