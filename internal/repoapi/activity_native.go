package repoapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const (
	activityMaxBranches  = 64
	activityBranchCalls  = 12
	activityPageSize     = 64
	activityHistoryCalls = 14
	activityMaxRevisions = 8192
	activityOutputLimit  = 2 << 20
)

var (
	errActivityIncomplete = errors.New("the reported branch history could not be completely inspected within its limits")
	errActivityMoreWork   = errors.New("the reported branch history needs another bounded read batch")
)

type activityRevision struct {
	parents        branchParents
	millis         int64
	recordedAuthor string
}

type activityHistoryRead func(context.Context, ...string) ([]loreEvent, error)

// Each catalogue starts with one complete listing, then verifies each
// reported ID exactly. A large inventory is never forced through one token.
type activityInventory struct {
	ids  []string
	tips map[string]string
	next int
}

func (inventory *activityInventory) readBatch(ctx context.Context, read activityHistoryRead) error {
	if inventory.ids == nil {
		events, err := read(ctx, "branch", "list")
		if err != nil {
			return err
		}
		branches, err := confirmedRemoteBranches(events, true)
		if err != nil {
			return err
		}
		if len(branches) == 0 || len(branches) > activityMaxBranches {
			return errActivityIncomplete
		}
		ids := make(map[string]struct{}, len(branches))
		for _, branch := range branches {
			id := strings.ToLower(branch.BranchID)
			if _, duplicate := ids[id]; duplicate {
				return errActivityIncomplete
			}
			ids[id] = struct{}{}
		}
		inventory.ids = slices.Sorted(maps.Keys(ids))
		inventory.tips = make(map[string]string, len(ids))
	}
	for stop := min(len(inventory.ids), inventory.next+activityBranchCalls); inventory.next < stop; inventory.next++ {
		if !activityHasReadTime(ctx) {
			return errActivityMoreWork
		}
		id := inventory.ids[inventory.next]
		events, err := read(ctx, "branch", "info", id)
		if err != nil {
			return err
		}
		tip, err := confirmedBranchTip(events, id)
		if err != nil {
			return err
		}
		if tip.Revision != "" {
			inventory.tips[id] = tip.Revision
			continue
		}
		for _, event := range events {
			if event.TagName != "branchInfo" {
				continue
			}
			var branch struct{ Archived bool }
			if json.Unmarshal(event.Data, &branch) != nil {
				return errActivityIncomplete
			}
			// The list can include a now-archived branch; the exact lookup
			// decides. Keep genuinely empty live branches in the inventory.
			if !branch.Archived {
				inventory.tips[id] = ""
			}
			break
		}
	}
	if inventory.next != len(inventory.ids) {
		return errActivityMoreWork
	}
	if len(inventory.tips) == 0 {
		return errActivityIncomplete
	}
	return nil
}

const activityNativeCallTimeout = 3 * time.Second

func activityHasReadTime(ctx context.Context) bool {
	deadline, ok := ctx.Deadline()
	return ctx.Err() == nil && (!ok || time.Until(deadline) > activityNativeCallTimeout)
}

func readActivityHistoryPage(events []loreEvent, repository, pin string) (map[string]activityRevision, error) {
	rows := make(map[string]activityRevision, activityPageSize)
	var current string
	var timestampSeen, authorSeen, begin, complete bool
	next := pin
	for _, event := range events {
		switch event.TagName {
		case "revisionHistory":
			var header struct{ Repository string }
			if begin || complete || json.Unmarshal(event.Data, &header) != nil || !strings.EqualFold(header.Repository, repository) {
				return nil, errActivityIncomplete
			}
			begin = true
		case "revisionHistoryEntry":
			var item struct {
				Revision string
				Parent   branchParents
			}
			if !begin || complete || len(rows) >= activityPageSize || json.Unmarshal(event.Data, &item) != nil ||
				!strings.EqualFold(item.Revision, next) || !fullMergeHash(item.Revision, 64) {
				return nil, errActivityIncomplete
			}
			current = strings.ToLower(item.Revision)
			if _, duplicate := rows[current]; duplicate {
				return nil, errActivityIncomplete
			}
			for i, parent := range item.Parent {
				if len(parent) != 64 || !isRevisionHash(parent) || strings.EqualFold(parent, current) {
					return nil, errActivityIncomplete
				}
				item.Parent[i] = strings.ToLower(parent)
			}
			next = item.Parent[0]
			rows[current] = activityRevision{parents: item.Parent}
			timestampSeen, authorSeen = false, false
		case "metadata":
			if current == "" || complete {
				continue
			}
			var metadata loreMetadata
			if json.Unmarshal(event.Data, &metadata) != nil {
				return nil, errActivityIncomplete
			}
			row := rows[current]
			switch metadata.Key {
			case "timestamp":
				if timestampSeen || metadata.Value.TagName != "numeric" || json.Unmarshal(metadata.Value.Data, &row.millis) != nil ||
					row.millis <= 0 || row.millis >= 253402300800000 {
					return nil, errActivityIncomplete
				}
				timestampSeen = true
			case "created-by":
				var value string
				if authorSeen || metadata.Value.TagName != "string" || json.Unmarshal(metadata.Value.Data, &value) != nil {
					row.recordedAuthor = ""
				} else {
					row.recordedAuthor = safeActivityAuthor(value)
				}
				authorSeen = true
			}
			rows[current] = row
		case "complete":
			var terminal struct{ Status *int }
			// The stock process may print an auxiliary completion after the
			// command. Only status zero is accepted; auxiliary auth failures
			// are deliberately never normalized into successful history.
			if !begin || len(rows) == 0 || json.Unmarshal(event.Data, &terminal) != nil ||
				terminal.Status == nil || *terminal.Status != 0 {
				return nil, errActivityIncomplete
			}
			complete = true
		}
	}
	if !complete {
		return nil, errActivityIncomplete
	}
	return rows, nil
}

func safeActivityAuthor(raw string) string {
	name := strings.Join(strings.Fields(raw), " ")
	lower := strings.ToLower(name)
	switch lower {
	case "", "unknown", "unknown user", "unknown author", "anonymous", "unattributed", "sourcelab mirror":
		return ""
	}
	for _, marker := range []string{"ghp_", "github_pat_", "sk-", "xox", "token-"} {
		if strings.HasPrefix(lower, marker) {
			return ""
		}
	}
	for _, word := range strings.FieldsFunc(name, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r) }) {
		if len(word) > 24 || (len(word) >= 16 && isRevisionHash(word)) {
			return ""
		}
	}
	letters, count := 0, 0
	for _, r := range name {
		count++
		if unicode.IsLetter(r) {
			letters++
			continue
		}
		if !unicode.IsDigit(r) && !unicode.IsMark(r) && !strings.ContainsRune(" .'-_", r) {
			return ""
		}
	}
	if letters == 0 || count > 48 || len(name) > 128 {
		return ""
	}
	// All standard UUIDs and coalesced raw hashes are opaque identities, not labels.
	if isUUID(name) || (len(name) >= 16 && isRevisionHash(name)) {
		return ""
	}
	return name
}

// Walk only immutable revision metadata, never a checkout, tree, or file.
// An authored timestamp isn't a valid stop condition: imports can backdate
// or reorder it. Follow both parents until all advertised tips are closed.
func walkReportedActivity(ctx context.Context, read activityHistoryRead, repository string, tips map[string]string,
	memo, seed map[string]activityRevision, budget int) (map[string]activityRevision, error) {
	seen := make(map[string]activityRevision)
	pending := slices.Sorted(maps.Values(tips))
	for len(pending) != 0 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		pin := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if strings.Trim(pin, "0") == "" {
			continue
		}
		if _, done := seen[pin]; done {
			continue
		}
		if len(seen) == activityMaxRevisions {
			return nil, errActivityIncomplete
		}
		row, ok := memo[pin]
		if !ok {
			if cached, retained := seed[pin]; retained {
				// Use only seeds reached from this pass's confirmed pins.
				// Metadata of deleted branches cannot consume the new cap.
				if len(memo) >= activityMaxRevisions {
					return nil, errActivityIncomplete
				}
				memo[pin], row, ok = cached, cached, true
			}
		}
		if !ok {
			if budget <= 0 || !activityHasReadTime(ctx) {
				return nil, errActivityMoreWork
			}
			budget--
			events, err := read(ctx, "history", "--oneline", "--revision", pin, strconv.Itoa(activityPageSize))
			if err != nil {
				return nil, err
			}
			page, err := readActivityHistoryPage(events, repository, pin)
			if err != nil {
				return nil, err
			}
			for id, revision := range page {
				old, exists := memo[id]
				if !exists {
					old, exists = seed[id]
				}
				if exists && old != revision {
					return nil, fmt.Errorf("%w: a revision returned conflicting metadata", errActivityIncomplete)
				}
			}
			for id, revision := range page {
				if _, exists := memo[id]; !exists && len(memo) >= activityMaxRevisions {
					return nil, errActivityIncomplete
				}
				memo[id] = revision
			}
			row = memo[pin]
		}
		if row.millis == 0 {
			return nil, errActivityIncomplete
		} // Undated is not zero activity.
		seen[pin] = row
		pending = append(pending, row.parents[:]...)
	}
	return seen, nil
}

func (s *Server) activityNativeReader(ctx context.Context, key commitActivityKey) (activityHistoryRead, func(), error) {
	tokens, ok := s.tokens.(branchReadTokens)
	cli, native := s.lore.(interface {
		RunLimitedWithAccessToken(context.Context, string, string, int, ...string) (string, error)
	})
	if !ok || !native || s.remote == "" {
		return nil, nil, errLoreUnavailable
	}
	repo, err := s.currentActivityRepository(ctx, key)
	if err != nil {
		return nil, nil, err
	}
	dir, err := s.repositoryWorkspace(ctx, repo)
	if err != nil || !mergeCloneMatches(dir, repo) {
		return nil, nil, errLoreUnavailable
	}
	token, release, err := tokens.LoreBranchReadToken(ctx, key.actor, key.repository, key.native)
	if err != nil || token == "" || release == nil {
		if release != nil {
			release()
		}
		return nil, nil, errLoreUnavailable
	}
	read := func(ctx context.Context, args ...string) ([]loreEvent, error) {
		child, cancel := context.WithTimeout(ctx, activityNativeCallTimeout)
		defer cancel()
		flags := []string{"--json", "--no-block", "--no-gc", "--remote"}
		data, err := cli.RunLimitedWithAccessToken(child, dir, token, activityOutputLimit, append(flags, args...)...)
		if err != nil {
			return nil, err
		}
		return parseLoreEvents(data), nil
	}
	return read, release, nil
}
