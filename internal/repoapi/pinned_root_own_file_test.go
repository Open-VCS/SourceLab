package repoapi

import (
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/Open-VCS/SourceLab/internal/lore"
	"github.com/Open-VCS/sourcelab-runner/pipeline"
	"github.com/google/uuid"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPinnedRootOwnFileDistinguishesMissingFromReadFailure(t *testing.T) {
	for _, filename := range []string{codeOwnersFilename, ".sourcelab-ci.yml"} {
		t.Run(filename, func(t *testing.T) {
			begin := loreEvent{TagName: "repositoryDumpBegin", Data: []byte(`{"Repository":"native","Revision":"revision"}`)}
			end := loreEvent{TagName: "repositoryDumpEnd", Data: []byte(`{}`)}
			done := loreEvent{TagName: "complete", Data: []byte(`{"Status":0}`)}
			file := func(name string, flags, size int) loreEvent {
				return loreEvent{TagName: "repositoryStateDumpNode", Data: []byte(fmt.Sprintf(`{"Name":%q,"Flags":%d,"Size":%d,"Mode":420,"TypeData":"addr abc"}`, name, flags, size))}
			}
			for _, tc := range []struct {
				name            string
				events          []loreEvent
				present, failed bool
			}{
				{"genuinely absent", []loreEvent{begin, file("other.txt", 0, 1), end, done}, false, false},
				{"regular file", []loreEvent{begin, file(filename, 0, 8), end, done}, true, false},
				{"wrong repository", []loreEvent{{TagName: begin.TagName, Data: []byte(`{"Repository":"different","Revision":"revision"}`)}, end, done}, false, true},
				{"wrong revision", []loreEvent{{TagName: begin.TagName, Data: []byte(`{"Repository":"native","Revision":"different"}`)}, end, done}, false, true},
				{"incomplete", []loreEvent{begin, end}, false, true},
				{"failed completion", []loreEvent{begin, end, {TagName: "complete", Data: []byte(`{"Status":1}`)}}, false, true},
				{"directory", []loreEvent{begin, file(filename+"/", 0, 8), end, done}, false, true},
				{"link", []loreEvent{begin, file(filename, 2, 8), end, done}, false, true},
				{"oversized", []loreEvent{begin, file(filename, 0, 33<<10), end, done}, false, true},
				{"duplicate", []loreEvent{begin, file(filename, 0, 8), file(filename, 0, 8), end, done}, false, true},
			} {
				t.Run(tc.name, func(t *testing.T) {
					size, found, err := pinnedRootOwnFile(tc.events, "native", "revision", filename, 32<<10)
					if (err != nil) != tc.failed || (!tc.failed && (found != tc.present || found && size != 8)) {
						t.Fatalf("size=%d found=%t err=%v", size, found, err)
					}
					if filename != ".sourcelab-ci.yml" {
						return
					}
					e := normalizeError(classifyPinnedPipelineMissing(tc.events, "native", "revision", nil))
					want := http.StatusServiceUnavailable
					if !tc.failed && !tc.present {
						want = http.StatusNotFound
					}
					if e.status != want {
						t.Fatalf("status=%d want=%d", e.status, want)
					}
					if z := normalizeError(classifyPinnedPipelineMissing(tc.events, "native", "revision", errors.New("command failed"))); z.status != http.StatusServiceUnavailable {
						t.Fatalf("command error status=%d", z.status)
					}
				})
			}
		})
	}
}

func TestOfficialPipelineAbsenceIsVerified(t *testing.T) {
	f := newNativeMergeTrial(t)
	cli, err := lore.Open(f.bin)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", f.home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(f.home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(f.home, ".local", "share"))
	db := newPullSettingsDB(t)
	actor := seedBase(t, db).OwnerID
	server := RegisterWithOptions(http.NewServeMux(), db, testUserID, cli, Options{Root: f.root, RemoteBaseURL: strings.TrimSuffix(f.remoteURL, "/owner/native-merge")})
	root := uuid.NewString()
	workspace := filepath.Join(f.root, root)
	if err := os.Mkdir(workspace, 0o700); err != nil {
		t.Fatal(err)
	}
	f.run(workspace, "repository", "create", f.remoteURL)
	raw, err := os.ReadFile(filepath.Join(workspace, ".lore", "id"))
	if err != nil {
		t.Fatal(err)
	}
	native := hex.EncodeToString(raw)
	repo := &repository{StorageID: root, LoreRepositoryID: &native}
	f.commit(workspace, "README.md", "# Fixture")
	empty := f.get(workspace, "main", false).Latest
	if _, err := server.readPinnedPipeline(t.Context(), repo, actor, empty); err == nil || normalizeError(err).status != http.StatusNotFound {
		t.Fatalf("valid pinned absence was not classified: %v", err)
	}
	wrong := strings.Repeat("0", 64)
	if wrong == empty {
		wrong = strings.Repeat("1", 64)
	}
	if _, err := server.readPinnedPipeline(t.Context(), repo, actor, wrong); err == nil || normalizeError(err).status == http.StatusNotFound {
		t.Fatalf("unavailable pin reported genuine absence: %v", err)
	}
	f.commit(workspace, pipeline.Filename, "version: 1\nsteps: [[echo, hello]]\n")
	configured := f.get(workspace, "main", false).Latest
	if got, err := server.readPinnedPipeline(t.Context(), repo, actor, configured); err != nil || got.Plan.Version != 1 {
		t.Fatalf("configured pipeline read: %v / %v", got.Plan.Version, err)
	}
	if _, err := server.readPinnedPipeline(t.Context(), repo, actor, empty); err == nil || normalizeError(err).status != http.StatusNotFound {
		t.Fatalf("reading old revision followed new tip: %v", err)
	}
}
