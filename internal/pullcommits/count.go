// Package pullcommits verifies a pull request commit limit on a revision DAG.
package pullcommits

import (
	"context"
	"errors"
	"fmt"
)

var ErrUnverified = errors.New("could not verify the pull request's complete Lore ancestry within the verification budget")

// LimitError proves head has more source-only commits than allowed. It does
// not claim an exact total when the walk stopped early.
type LimitError struct{ Limit int64 }

func (e *LimitError) Error() string {
	return fmt.Sprintf("This comparison has more than the effective limit of %d source-only commits. Split the changes into smaller pull requests or ask an administrator to review the policy.", e.Limit)
}

// ReadParents returns all parents of a verified pin, with no zero sentinels.
// Count checks |ancestors(head) \ ancestors(base)| without counting the base
// itself. A base-reaching node is known exclusive (the native DAG cannot
// contain a cycle). Other source candidates must be checked against the
// complete target ancestry, unless all are proved shared before it finishes.
func Count(ctx context.Context, base, head string, limit int64, budget int, readParents func(context.Context, string) ([]string, error)) (int64, error) {
	if base == head {
		return 0, nil
	}
	if base == "" || head == "" || budget < 1 || readParents == nil {
		return 0, ErrUnverified
	}
	nodes := make(map[string][]string)
	load := func(pin string) ([]string, error) {
		if ctx.Err() != nil {
			return nil, ErrUnverified
		}
		if parents, seen := nodes[pin]; seen {
			return parents, nil
		}
		if len(nodes) >= budget {
			return nil, ErrUnverified
		}
		parents, err := readParents(ctx, pin)
		if err != nil {
			return nil, ErrUnverified
		}
		nodes[pin] = parents
		return parents, nil
	}

	const visiting, reachesBase, unresolved = 1, 2, 3
	marks := make(map[string]int)
	uncertain := make(map[string]struct{})
	var exclusive int64
	var walkSource func(string) (bool, error)
	walkSource = func(pin string) (bool, error) {
		if pin == base {
			return true, nil
		}
		switch marks[pin] {
		case reachesBase:
			return true, nil
		case unresolved:
			return false, nil
		case visiting:
			return false, ErrUnverified
		}
		marks[pin] = visiting
		parents, err := load(pin)
		if err != nil {
			return false, err
		}
		proven := false
		for _, parent := range parents {
			seen, err := walkSource(parent)
			if err != nil {
				return false, err
			}
			proven = proven || seen
		}
		if proven {
			marks[pin] = reachesBase
			exclusive++
			if limit > 0 && exclusive > limit {
				return false, &LimitError{limit}
			}
		} else {
			marks[pin] = unresolved
			uncertain[pin] = struct{}{}
		}
		return proven, nil
	}
	if _, err := walkSource(head); err != nil {
		return 0, err
	}
	if len(uncertain) == 0 {
		return exclusive, nil
	}

	seen := make(map[string]int)
	var walkBase func(string) error
	walkBase = func(pin string) error {
		if len(uncertain) == 0 {
			return nil
		}
		if marks[pin] == reachesBase || seen[pin] == visiting {
			return ErrUnverified // cycle or contradictory native metadata
		}
		if seen[pin] == reachesBase {
			return nil
		}
		seen[pin] = visiting
		delete(uncertain, pin)
		if len(uncertain) != 0 {
			parents, err := load(pin)
			if err != nil {
				return err
			}
			for _, parent := range parents {
				if err := walkBase(parent); err != nil {
					return err
				}
			}
		}
		seen[pin] = reachesBase
		return nil
	}
	if err := walkBase(base); err != nil {
		return 0, err
	}
	exclusive += int64(len(uncertain))
	if limit > 0 && exclusive > limit {
		return 0, &LimitError{limit}
	}
	return exclusive, nil
}

// A positive value is a ceiling. Zero contributes no ceiling and can never
// relax a restrictive policy from another scope.
func EffectiveLimit(limits ...int64) int64 {
	var effective int64
	for _, limit := range limits {
		if limit > 0 && (effective == 0 || limit < effective) {
			effective = limit
		}
	}
	return effective
}
