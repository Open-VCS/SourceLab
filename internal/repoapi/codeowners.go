package repoapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/hmarr/codeowners"
)

const (
	codeOwnersFilename     = "CODEOWNERS"
	maxCodeOwnersBytes     = 64 << 10
	maxCodeOwnerRules      = 256
	maxCodeOwnerPaths      = 2048
	maxCodeOwnerPathBytes  = 512 << 10
	maxCodeOwnerCandidates = 30
)

var errCodeOwnersUnavailable = errors.New("unable to verify the pinned Code Owners suggestions")

// CodeOwnerUsernames reads the root CODEOWNERS at the immutable target/base
// revision and applies it to all changed native file paths at the requested
// pins. Names are untrusted hints; the assignment API still resolves users
// through its normal ACL and never creates assignments from these hints.
func (s *Server) CodeOwnerUsernames(parent context.Context, user, repository, base, head string) ([]string, bool, error) {
	if user == "" || !isUUID(repository) || !fullMergeHash(base, 64) || !fullMergeHash(head, 64) || base == head {
		return nil, false, errCodeOwnersUnavailable
	}
	ctx, cancel := context.WithTimeout(parent, 12*time.Second)
	defer cancel()
	repo, err := s.repositoryForView(ctx, repository, user)
	if err != nil || repo.LoreRepositoryID == nil || !validLoreRepositoryID(*repo.LoreRepositoryID) {
		return nil, false, errCodeOwnersUnavailable
	}
	workspace, err := s.repositoryWorkspace(ctx, repo)
	if err != nil {
		return nil, false, errCodeOwnersUnavailable
	}
	run := func(args ...string) ([]loreEvent, error) {
		events, err := s.runLoreLimited(ctx, workspace, user, true, args...)
		if err != nil && s.remote != "" && ctx.Err() == nil {
			events, err = s.runLoreLimited(ctx, workspace, user, false, args...)
		}
		return events, err
	}
	events, err := run("repository", "dump", "--revision", base, "--max-depth=1")
	if err != nil {
		return nil, false, errCodeOwnersUnavailable
	}
	size, present, err := codeOwnersRootFile(events, *repo.LoreRepositoryID, base)
	if err != nil || !present {
		return nil, present, err
	}
	file, err := s.fetchFileTemp(ctx, workspace, user, codeOwnersFilename, base)
	if err != nil {
		return nil, true, errCodeOwnersUnavailable
	}
	defer file.cleanup()
	data, got, truncated, err := readFilePreview(file.path)
	if err != nil || truncated || got != size || len(data) != int(size) {
		return nil, true, errCodeOwnersUnavailable
	}
	events, err = run("revision", "diff", base, "--target", head)
	if err != nil {
		return nil, true, errCodeOwnersUnavailable
	}
	paths, err := codeOwnerChangedPaths(events)
	if err != nil {
		return nil, true, err
	}
	names, err := matchedCodeOwnerUsernames(data, paths)
	return names, true, err
}

// The complete base root metadata stream distinguishes a missing CODEOWNERS
// file from an unavailable revision or an unsupported object or link.
func codeOwnersRootFile(events []loreEvent, repository, revision string) (size int64, present bool, err error) {
	began, ended, complete := false, false, false
	for _, e := range events {
		switch e.TagName {
		case "repositoryDumpBegin":
			var pin struct{ Repository, Revision string }
			if began || ended || json.Unmarshal(e.Data, &pin) != nil ||
				!strings.EqualFold(pin.Repository, repository) || !strings.EqualFold(pin.Revision, revision) {
				return 0, false, errCodeOwnersUnavailable
			}
			began = true
		case "repositoryStateDumpNode":
			var node struct {
				Name, TypeData string
				Mode, Flags    uint32
				Size           *int64
			}
			if !began || ended || json.Unmarshal(e.Data, &node) != nil || node.Name == "" {
				return 0, false, errCodeOwnersUnavailable
			}
			if strings.TrimSuffix(node.Name, "/") != codeOwnersFilename {
				continue
			}
			if present || node.Name != codeOwnersFilename || node.Flags&^uint32(0x5) != 0 || node.Mode > 0x1fff ||
				node.Size == nil || *node.Size < 0 || *node.Size > maxCodeOwnersBytes || !strings.HasPrefix(node.TypeData, "addr ") {
				return 0, false, errCodeOwnersUnavailable
			}
			size, present = *node.Size, true
		case "repositoryDumpEnd":
			if !began || ended {
				return 0, false, errCodeOwnersUnavailable
			}
			ended = true
		case "complete":
			if !ended || complete || !successfulCodeOwnerLoreEvent(e.Data) {
				return 0, false, errCodeOwnersUnavailable
			}
			complete = true
		}
	}
	if !complete {
		return 0, false, errCodeOwnersUnavailable
	}
	return size, present, nil
}

func successfulCodeOwnerLoreEvent(data json.RawMessage) bool {
	var message struct{ Status *int }
	return json.Unmarshal(data, &message) == nil && message.Status != nil && *message.Status == 0
}

func codeOwnerChangedPaths(events []loreEvent) ([]string, error) {
	paths := map[string]struct{}{}
	var pathBytes int
	complete := false
	for _, e := range events {
		switch e.TagName {
		case "revisionDiffFile":
			var event struct {
				Path, FromPath, Action string
				OldIsFile, NewIsFile   int
			}
			if complete || json.Unmarshal(e.Data, &event) != nil || event.Action == "" {
				return nil, errCodeOwnersUnavailable
			}
			if event.OldIsFile == 0 && event.NewIsFile == 0 {
				continue
			}
			candidates := []string{event.Path}
			if event.Action == "move" {
				candidates = append(candidates, event.FromPath)
			}
			for _, name := range candidates {
				if !validRepositoryPath(name) || len(name) > 4096 {
					return nil, errCodeOwnersUnavailable
				}
				if _, exists := paths[name]; !exists {
					paths[name] = struct{}{}
					pathBytes += len(name)
				}
			}
			if len(paths) > maxCodeOwnerPaths || pathBytes > maxCodeOwnerPathBytes {
				return nil, errCodeOwnersUnavailable
			}
		case "complete":
			if complete || !successfulCodeOwnerLoreEvent(e.Data) {
				return nil, errCodeOwnersUnavailable
			}
			complete = true
		}
	}
	if !complete {
		return nil, errCodeOwnersUnavailable
	}
	return slices.Sorted(maps.Keys(paths)), nil
}

func matchedCodeOwnerUsernames(contents []byte, paths []string) ([]string, error) {
	if len(contents) > maxCodeOwnersBytes || !utf8.Valid(contents) || bytes.IndexByte(contents, 0) >= 0 {
		return nil, errCodeOwnersUnavailable
	}
	rules, err := codeowners.ParseFile(bytes.NewReader(contents), codeowners.WithOwnerMatchers([]codeowners.OwnerMatcher{
		codeowners.OwnerMatchFunc(codeowners.MatchUsernameOwner),
	}))
	if err != nil || len(rules) > maxCodeOwnerRules {
		return nil, errCodeOwnersUnavailable
	}
	names := map[string]struct{}{}
	for _, path := range paths {
		rule, err := rules.Match(path)
		if err != nil {
			return nil, errCodeOwnersUnavailable
		}
		if rule == nil {
			continue
		}
		for _, owner := range rule.Owners {
			names[strings.ToLower(owner.Value)] = struct{}{}
			if len(names) > maxCodeOwnerCandidates {
				return nil, errCodeOwnersUnavailable
			}
		}
	}
	return slices.Sorted(maps.Keys(names)), nil
}
