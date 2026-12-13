package repoapi

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"
)

const wikiHistoryBatch = lastChangeBatch

var wikiHistorySlots = make(chan struct{}, 2)

type wikiHistory struct {
	Entries  []lastChangeEntry `json:"entries"`
	Examined int               `json:"examined"`
	Complete bool              `json:"complete"`
}

// A browse request never scans history by default. On demand, inspect a
// limited first-parent window for the exact literal page, not other files.
func (s *Server) recentWikiHistory(ctx context.Context, workspace, token, loreID, branch, tip, page string) (wikiHistory, error) {
	history := wikiHistory{Entries: []lastChangeEntry{}}
	select {
	case wikiHistorySlots <- struct{}{}:
		defer func() { <-wikiHistorySlots }()
	default:
		return history, errors.New("wiki history is busy")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	read := func(args ...string) ([]loreEvent, error) {
		return s.runMirrorLore(ctx, workspace, token, false, append([]string{"--no-block", "--remote"}, args...)...)
	}
	events, err := read("history", "--oneline", "--revision", branch+"@"+tip, strconv.Itoa(wikiHistoryBatch))
	if err != nil {
		return history, err
	}
	commits, err := verifiedWikiHistory(events, loreID, branch, tip)
	if err != nil {
		return history, err
	}
	for _, commit := range commits {
		var changed bool
		if commit.parent == emptyLoreRevision {
			// Lore does not accept the zero revision as a diff source. Read
			// the verified initial tree instead; not every page existed then.
			var root []loreEvent
			root, err = read("repository", "dump", "--revision", commit.revision)
			if err == nil {
				changed, err = exactWikiHistoryRoot(root, loreID, commit.revision, page)
			}
		} else {
			var edge []loreEvent
			edge, err = read("revision", "diff", commit.parent, "--target", commit.revision, "--path", page)
			if err == nil {
				changed, err = exactWikiHistoryDiff(edge, page)
			}
		}
		if err != nil {
			break
		}
		if changed {
			history.Entries = append(history.Entries, lastChangeEntry{
				Path: page, Revision: commit.revision, Summary: commit.summary, CommittedAt: commit.committedAt,
			})
		}
		history.Examined++
		if commit.parent == emptyLoreRevision {
			history.Complete = true
			break
		}
	}
	if history.Examined == 0 {
		return history, errLastChangeHistory
	}
	return history, nil
}

func verifiedWikiHistory(events []loreEvent, loreID, branch, tip string) ([]lastChangeCommit, error) {
	verified := false
	for _, event := range events {
		switch event.TagName {
		case "revisionHistory":
			var row struct{ Repository, Branch string }
			if verified || json.Unmarshal(event.Data, &row) != nil || row.Repository != loreID || row.Branch != branch {
				return nil, errLastChangeHistory
			}
			verified = true
		case "revisionHistoryEntry":
			if !verified {
				return nil, errLastChangeHistory
			}
		}
	}
	if !verified {
		return nil, errLastChangeHistory
	}
	return lastChangeHistory(events, tip)
}

func exactWikiHistoryDiff(events []loreEvent, page string) (bool, error) {
	var changed, complete bool
	for _, event := range events {
		switch event.TagName {
		case "complete":
			var result struct{ Status *int }
			if complete || json.Unmarshal(event.Data, &result) != nil || result.Status == nil || *result.Status != 0 {
				return false, errLastChangeHistory
			}
			complete = true
		case "revisionDiffFile":
			var row struct {
				Path, FromPath       string
				OldIsFile, NewIsFile int
			}
			if complete || json.Unmarshal(event.Data, &row) != nil || row.Path == "" {
				return false, errLastChangeHistory
			}
			if (row.OldIsFile == 1 || row.NewIsFile == 1) && (row.Path == page || row.FromPath == page) {
				changed = true
			}
		}
	}
	if !complete {
		return false, errLastChangeHistory
	}
	return changed, nil
}

// A successful bounded dump proves presence or absence at the initial pin.
// An oversized or incomplete dump leaves history explicitly partial.
func exactWikiHistoryRoot(events []loreEvent, loreID, pin, page string) (bool, error) {
	if !verifiedDumpPin(events, pin) {
		return false, errLastChangeHistory
	}
	found := false
	for _, event := range events {
		switch event.TagName {
		case "repositoryDumpBegin":
			var row struct{ Repository string }
			if json.Unmarshal(event.Data, &row) != nil || row.Repository != loreID {
				return false, errLastChangeHistory
			}
		case "repositoryStateDumpNode":
			var node loreDumpNode
			if json.Unmarshal(event.Data, &node) != nil || node.Name == "" {
				return false, errLastChangeHistory
			}
			if node.Name == page && strings.HasPrefix(node.TypeData, "addr ") && node.Flags&^uint32(0x5) == 0 && node.Mode <= 0x1fff {
				found = true
			}
		}
	}
	return found, nil
}
