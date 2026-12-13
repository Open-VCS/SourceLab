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

func (s *Server) wikiPages(ctx context.Context, workspace, token, loreID, tip string) (pages []string, limited bool) {
	cli, ok := s.lore.(interface {
		BinaryPath() string
		MirrorReadEnvironment(string, string) []string
	})
	if !ok {
		return nil, true
	}
	scratch, err := os.MkdirTemp(filepath.Dir(workspace), ".wiki-index-")
	if err != nil {
		return nil, true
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
				pinned = json.Unmarshal(data, &pin) == nil && pin.Repository == loreID && pin.Revision == tip
				if !pinned {
					return errors.New("wiki index pin did not match")
				}
			case "repositoryDumpEnd":
				complete = pinned
			case "repositoryStateDumpNode":
				if !pinned || complete {
					return errors.New("wiki index has no verified pin")
				}
				nodes++
				if nodes > 4096 {
					return errWikiIndexFull
				}
				var item struct {
					loreDumpNode
					Size *uint64
				}
				if json.Unmarshal(data, &item) == nil && item.Name != wikiHomeFile && validWikiPageName(item.Name) &&
					strings.HasPrefix(item.TypeData, "addr ") && item.Flags&^uint32(0x5) == 0 && item.Mode <= 0x1fff && item.Size != nil && *item.Size <= maxWikiHomeBytes {
					if len(pages) == wikiPageLimit {
						return errWikiIndexFull
					}
					pages = append(pages, item.Name)
				}
			}
			return nil
		})
	if !pinned || (!complete && !errors.Is(err, errWikiIndexFull)) || (err != nil && !errors.Is(err, errWikiIndexFull)) {
		return nil, true
	}
	slices.Sort(pages)
	return slices.Compact(pages), errors.Is(err, errWikiIndexFull)
}
