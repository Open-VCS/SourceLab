package repoapi

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
)

func TestLoreDumpLinkLabelsKeepLegacyTreeAndFinderPaths(t *testing.T) {
	revision := strings.Repeat("b", 64)
	linked := "link " + strings.Repeat("1", 32) + " rev " + strings.Repeat("2", 64) + " node 7"
	blob := "addr " + strings.Repeat("3", 64)
	node := func(name, data string, id, flags int) string {
		return fmt.Sprintf(`{"tagName":"repositoryStateDumpNode","data":{"name":%q,"id":%d,"mode":0,"size":0,"flags":%d,"typeData":%q}}`, name, id, flags, data)
	}

	for _, stock := range []struct{ version, suffix string }{{"0.15.0", ""}, {"0.16.0", "/"}} {
		t.Run(stock.version, func(t *testing.T) {
			db := newTestDB(t)
			seed := seedBase(t, db)
			repoID, _ := insertActiveRepository(t, db, seed, "private")
			cli := &fakeCLI{run: func(_ context.Context, _ string, offline bool, args []string) (string, error) {
				prefix := []string{"--json", "repository", "dump"}
				if !offline || len(args) < len(prefix) || !slices.Equal(args[:len(prefix)], prefix) || argValue(args, "--revision") != revision {
					t.Fatalf("unexpected Lore command: %v (%t)", args, offline)
				}
				lines := []string{`{"tagName":"repositoryDumpBegin","data":{"revision":"` + revision + `"}}`}
				switch {
				case argValue(args, "--max-depth") == "1" && argValue(args, "--path") == "":
					lines = append(lines,
						node("README.md", blob, 1, 1),
						node("vendor/", "child 4", 2, 0),
						node("compiled"+stock.suffix, linked, 3, 2))
				case argValue(args, "--max-depth") == "2" && argValue(args, "--path") == "vendor":
					lines = append(lines,
						node("vendor/", "child 4", 2, 0),
						node("vendor/lib"+stock.suffix, linked, 4, 2),
						node("vendor/keep.txt", blob, 5, 1),
						node("vendor/source/", "child 6", 6, 0),
						node("vendor//lib-invalid"+stock.suffix, linked, 7, 2))
				case argValue(args, "--max-depth") == "" && argValue(args, "--path") == "":
					lines = append(lines,
						node("vendor/lib"+stock.suffix, linked, 4, 2),
						node("vendor/lib-notes.txt", blob, 5, 1),
						node("vendor/lib-sources/", "child 6", 6, 0),
						node("vendor//lib-invalid"+stock.suffix, linked, 7, 2),
						node("vendor/lib-untyped/", blob, 8, 1))
				default:
					t.Fatalf("unexpected Lore dump scope: %v", args)
				}
				lines = append(lines, `{"tagName":"repositoryDumpEnd","data":{}}`, `{"tagName":"complete","data":{"status":0}}`)
				return strings.Join(lines, "\n"), nil
			}}
			mux := newTestMux(t, db, cli, t.TempDir())
			api := "/api/v1/repos/" + repoID
			root := request(t, mux, http.MethodGet, api+"/tree?revision="+revision, seed.OwnerID, nil)
			rootTree := decode[treeResponse](t, root)
			if want := []treeEntryResponse{{Path: "README.md", Kind: "file"}, {Path: "vendor", Kind: "dir"}, {Path: "compiled", Kind: "file"}}; root.Code != 200 || rootTree.VerifiedRevision != revision || !slices.Equal(rootTree.Entries, want) {
				t.Fatalf("root dump should keep the original file/link display and genuine folder: %d %+v", root.Code, rootTree)
			}
			folder := request(t, mux, http.MethodGet, api+"/tree?path=vendor&revision="+revision, seed.OwnerID, nil)
			folderTree := decode[treeResponse](t, folder)
			if want := []treeEntryResponse{{Path: "vendor/lib", Kind: "file"}, {Path: "vendor/keep.txt", Kind: "file"}, {Path: "vendor/source", Kind: "dir"}}; folder.Code != 200 || !slices.Equal(folderTree.Entries, want) {
				t.Fatalf("scoped dump should use canonical paths and reject malformed node paths: %d %+v", folder.Code, folderTree)
			}
			finder := request(t, mux, http.MethodGet, api+"/find-files?q=lib&revision="+revision, seed.OwnerID, nil)
			results := decode[struct{ Items []treeEntryResponse }](t, finder)
			if want := []treeEntryResponse{{Path: "vendor/lib", Kind: "file"}, {Path: "vendor/lib-notes.txt", Kind: "file"}}; finder.Code != 200 || !slices.Equal(results.Items, want) {
				t.Fatalf("quick finder should keep the legacy link and not normalize true directory, invalid or untyped paths: %d %+v", finder.Code, results)
			}
		})
	}
}
