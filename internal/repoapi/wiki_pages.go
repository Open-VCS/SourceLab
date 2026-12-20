package repoapi

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/mirrorbridge"
)

const wikiPageLimit = 200

// Names used in a sparse Lore view must be literal paths, not glob patterns.
// This also keeps web edits away from metadata files and hidden folders.
var wikiPathSegment = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 _.-]{0,95}$`)

func validWikiPageName(name string) bool {
	return path.Ext(name) == ".md" && validWikiLiteralPath(name)
}

func validWikiLiteralPath(name string) bool {
	if len(name) > 240 {
		return false
	}
	for _, segment := range strings.Split(name, "/") {
		if !wikiPathSegment.MatchString(segment) || strings.TrimRight(segment, " .") != segment {
			return false
		}
	}
	return true
}

func wikiSelectedPage(value string) string {
	if value == "" {
		return wikiHomeFile
	}
	return value
}

var errWikiIndexFull = errors.New("wiki index budget reached")

type wikiTreeNode struct {
	loreDumpNode
	Size *uint64
}

// Walk the confirmed tree at the exact native pin. An incomplete walk is
// useful for the page index, but must never prove that a path is unoccupied.
func (s *Server) walkWikiTree(ctx context.Context, workspace, token, loreID, tip string, visit func(wikiTreeNode) error) error {
	cli, ok := s.lore.(interface {
		BinaryPath() string
		MirrorReadEnvironment(string, string) []string
	})
	if !ok {
		return errLoreUnavailable
	}
	scratch, err := os.MkdirTemp(filepath.Dir(workspace), ".wiki-index-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(scratch)
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	pinned, complete, nodes := false, false, 0
	err = mirrorbridge.WalkRemoteLoreDump(ctx, cli.BinaryPath(), workspace, tip, cli.MirrorReadEnvironment(scratch, token),
		func(tag string, data json.RawMessage) error {
			switch tag {
			case "repositoryDumpBegin":
				var pin struct{ Repository, Revision string }
				if pinned || json.Unmarshal(data, &pin) != nil || pin.Repository != loreID || pin.Revision != tip {
					return errors.New("wiki index pin did not match")
				}
				pinned = true
			case "repositoryDumpEnd":
				if !pinned || complete {
					return errors.New("wiki index completion was not verified")
				}
				complete = true
			case "repositoryStateDumpNode":
				var item wikiTreeNode
				if !pinned || complete || json.Unmarshal(data, &item) != nil || item.Name == "" {
					return errors.New("invalid wiki tree node")
				}
				nodes++
				if nodes > 4096 {
					return errWikiIndexFull
				}
				return visit(item)
			}
			return nil
		})
	if err == nil && (!pinned || !complete) {
		return errors.New("wiki index did not complete")
	}
	return err
}

func (s *Server) wikiPages(ctx context.Context, workspace, token, loreID, tip string) (pages []string, limited bool) {
	err := s.walkWikiTree(ctx, workspace, token, loreID, tip, func(item wikiTreeNode) error {
		if item.Name != wikiHomeFile && validWikiPageName(item.Name) &&
			strings.HasPrefix(item.TypeData, "addr ") && item.Flags&^uint32(0x5) == 0 &&
			item.Mode <= 0x1fff && item.Size != nil && *item.Size <= maxWikiHomeBytes {
			if len(pages) == wikiPageLimit {
				return errWikiIndexFull
			}
			pages = append(pages, item.Name)
		}
		return nil
	})
	if err != nil && !errors.Is(err, errWikiIndexFull) {
		return nil, true
	}
	slices.Sort(pages)
	return slices.Compact(pages), errors.Is(err, errWikiIndexFull)
}
