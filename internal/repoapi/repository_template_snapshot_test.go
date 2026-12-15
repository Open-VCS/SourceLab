package repoapi

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/lore"
	"github.com/google/uuid"
)

// The disposable Lore server runs without an authorization callback. Verify
// the application asks for initialization credentials, then remove only the
// synthetic token before invoking this otherwise unmodified Lore fixture.
type repositoryTemplateFixtureCLI struct {
	lore.CLI
	usedInitializationToken *bool
}

func (c repositoryTemplateFixtureCLI) Run(ctx context.Context, dir string, offline bool, args ...string) (string, error) {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "--access-token" && args[i+1] == "template-fixture-token" {
			*c.usedInitializationToken = true
			without := append(append([]string{}, args[:i]...), args[i+2:]...)
			return c.CLI.Run(ctx, dir, offline, without...)
		}
	}
	return c.CLI.Run(ctx, dir, offline, args...)
}

type repositoryTemplateFixtureTokens struct{}

func (repositoryTemplateFixtureTokens) LoreAccessToken(context.Context, string) (string, error) {
	return "", nil
}

func (repositoryTemplateFixtureTokens) LoreRepositoryInitializationToken(context.Context, string, string, string) (string, func(), error) {
	return "template-fixture-token", func() {}, nil
}

func TestRepositoryTemplateManifestRequiresCompletePortableFiles(t *testing.T) {
	type event struct{ tag, data string }
	begin := event{"repositoryDumpBegin", `{"repository":"native","revision":"pin"}`}
	node := func(fields string) event { return event{"repositoryStateDumpNode", fields} }
	file := node(`{"name":"Docs/file.txt","typeData":"addr a","size":4,"flags":1}`)
	end := event{"repositoryDumpEnd", "{}"}
	done := event{"complete", `{"status":0}`}
	policy := instanceconfig.SnapshotDownloadPolicy{MaxBytes: 4, MaxPaths: 2}
	for _, tc := range []struct {
		name   string
		events []event
		ok     bool
	}{
		{"exact", []event{begin, file, end, done}, true},
		{"wrong repository", []event{{begin.tag, `{"repository":"other","revision":"pin"}`}, file, end, done}, false},
		{"no complete", []event{begin, file, end}, false},
		{"unsuccessful complete", []event{begin, file, end, {done.tag, `{"status":1}`}}, false},
		{"duplicate complete", []event{begin, file, end, done, done}, false},
		{"missing size", []event{begin, node(`{"name":"folder/file","typeData":"addr a"}`), end, done}, false},
		{"executable", []event{begin, node(`{"name":"folder/file","typeData":"addr a","size":4,"mode":1}`), end, done}, false},
		{"nonregular", []event{begin, node(`{"name":"folder/file","typeData":"link a","size":4,"flags":1}`), end, done}, false},
		{"empty directory", []event{begin, node(`{"name":"folder/","typeData":"child a"}`), end, done}, false},
		{"alias", []event{begin, file, node(`{"name":"docs/other","typeData":"addr a","size":0}`), end, done}, false},
		{"too large", []event{begin, node(`{"name":"folder/file","typeData":"addr a","size":5}`), end, done}, false},
		{"too many paths", []event{begin, node(`{"name":"nested/folder/file","typeData":"addr a","size":4}`), end, done}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			snap, err := repositoryTemplateManifest(func(visit func(string, json.RawMessage) error) error {
				for _, e := range tc.events {
					if err := visit(e.tag, json.RawMessage(e.data)); err != nil {
						return err
					}
				}
				return nil
			}, "native", "pin", policy)
			if (err == nil) != tc.ok {
				t.Fatalf("manifest: %v, want success %v", err, tc.ok)
			}
			if tc.ok && (len(snap.files) != 1 || snap.bytes != 4 || snap.paths != 2) {
				t.Fatalf("wrong manifest: %+v", snap)
			}
		})
	}
}

func TestOfficialRepositoryTemplateUsesExactHistoricalCheckout(t *testing.T) {
	f := newNativeMergeTrial(t)
	cli, err := lore.Open(f.bin)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", f.home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(f.home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(f.home, ".local", "share"))
	id := uuid.NewString()
	workspace := filepath.Join(f.root, id)
	if err := os.Mkdir(workspace, 0o700); err != nil {
		t.Fatal(err)
	}
	f.run(workspace, "repository", "create", f.remoteURL)
	nativeBytes, err := os.ReadFile(filepath.Join(workspace, ".lore", "id"))
	if err != nil {
		t.Fatal(err)
	}
	native := hex.EncodeToString(nativeBytes)
	name := "Docs/Guide.txt"
	if err := os.Mkdir(filepath.Join(workspace, "Docs"), 0o700); err != nil {
		t.Fatal(err)
	}
	f.commit(workspace, name, "historical")
	pin := f.get(workspace, "main", true)
	f.commit(workspace, name, "new-tip")
	scratch := t.TempDir()
	s := &Server{lore: cli, root: f.root, mirrorWorkspace: scratch, remote: strings.TrimSuffix(f.remoteURL, "/owner/native-merge")}
	repo := &repository{StorageID: id, LoreRepositoryID: &native, LoreRemoteName: "owner/native-merge"}
	files, err := s.loadRepositoryTemplatePin(t.Context(), repo, "fixture", pin.ID, pin.Latest)
	if err != nil || len(files) != 1 || files[0].name != name || string(files[0].data) != "historical" {
		t.Fatalf("historical files: %v, err %v", files, err)
	}
	destination := filepath.Join(f.root, uuid.NewString())
	if err := os.Mkdir(destination, 0o700); err != nil {
		t.Fatal(err)
	}
	target := strings.TrimSuffix(f.remoteURL, "/native-merge") + "/template-target"
	f.run(destination, "repository", "create", target)
	targetIdentity, err := os.ReadFile(filepath.Join(destination, ".lore", "id"))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := writeRepositoryInitialFiles(destination, files); err != nil {
			t.Fatalf("write nested initializer attempt %d: %v", i+1, err)
		}
	}
	f.run(destination, "stage", name)
	f.run(destination, "commit", initialRepositoryCommit)
	revision := f.get(destination, "main", false).Latest
	if !s.verifyRepositoryInitialTree(t.Context(), destination, hex.EncodeToString(targetIdentity), revision, files) {
		t.Fatal("nested initial commit contents were not verified")
	}
	f.commit(destination, "Docs/Extra.txt", "unintended")
	newRevision := f.get(destination, "main", false).Latest
	if s.verifyRepositoryInitialTree(t.Context(), destination, hex.EncodeToString(targetIdentity), newRevision, files) {
		t.Fatal("nested initial verification accepted an extra file")
	}

	head, err := os.ReadFile(filepath.Join(workspace, name))
	if err != nil || string(head) != "new-tip" {
		t.Fatalf("source workspace changed: %s, err %v", head, err)
	}
	fixture := newCISharedAdminFixture(t)
	s.orm, s.userID, s.tokens = fixture.orm, testUserID, repositoryTemplateFixtureTokens{}
	usedInitializationToken := false
	s.lore = repositoryTemplateFixtureCLI{cli, &usedInitializationToken}
	fixture.exec(t, "UPDATE repositories SET storage_id=?, lore_repository_id=?, lore_remote_name=?, visibility='public' WHERE id=?",
		id, native, repo.LoreRemoteName, fixture.repoID)
	s.registerRepositoryTemplates(fixture.mux)
	templatePath := "/api/v1/repos/" + fixture.repoID + "/template"
	sharingPath := templatePath + "-sharing"
	owner, visitor := fixture.seed.OwnerID, fixture.seed.OutsiderID
	fixture.request(t, "GET", templatePath, "", nil, 401)
	fixture.request(t, "GET", templatePath, visitor, nil, 404)
	fixture.request(t, "GET", sharingPath, visitor, nil, 403)
	fixture.request(t, "PUT", sharingPath, visitor, map[string]any{"enabled": true, "generation": ""}, 403)
	var sharing templateSharingView
	if err := json.Unmarshal([]byte(fixture.request(t, "PUT", sharingPath, owner, map[string]any{"enabled": true, "generation": ""}, 200)), &sharing); err != nil ||
		!sharing.Enabled || !sharing.Available || sharing.Generation == "" {
		t.Fatalf("template sharing HTTP response: %+v, %v", sharing, err)
	}
	generation := sharing.Generation
	fixture.request(t, "PUT", sharingPath, owner, map[string]any{"enabled": false, "generation": ""}, 409)
	var selected repositoryTemplatePin
	if err := json.Unmarshal([]byte(fixture.request(t, "GET", templatePath, visitor, nil, 200)), &selected); err != nil ||
		selected.RepositoryID != fixture.repoID || selected.NativeID != native || selected.Generation != generation ||
		selected.Branch != pin.ID || selected.Revision != f.get(workspace, "main", false).Latest || selected.Revision == pin.Latest {
		t.Fatalf("shared template did not resolve the live default pin: %+v, %v", selected, err)
	}
	endpoint := "/api/v1/projects/" + fixture.seed.ProjectID + "/repos"
	fixture.mux.HandleFunc("POST /api/v1/projects/{project_id}/repos", s.createRepository)
	input := map[string]any{"slug": "copied-template", "visibility": "private", "template": repositoryTemplatePin{
		RepositoryID: fixture.repoID, NativeID: native, Generation: generation, Branch: pin.ID, Revision: pin.Latest,
	}}
	if got := request(t, fixture.mux, http.MethodPost, endpoint, fixture.seed.OutsiderID, input); got.Code != http.StatusForbidden {
		t.Fatalf("public source overrode destination authority: %d %s", got.Code, got.Body)
	}
	input["initialize_readme"] = true
	if got := request(t, fixture.mux, http.MethodPost, endpoint, owner, input); got.Code != http.StatusUnprocessableEntity {
		t.Fatalf("template accepted incompatible initial files: %d %s", got.Code, got.Body)
	}
	delete(input, "initialize_readme")
	created := request(t, fixture.mux, http.MethodPost, endpoint, owner, input)
	if created.Code != http.StatusCreated || !usedInitializationToken {
		t.Fatalf("create from template: %d %s", created.Code, created.Body)
	}
	createdRepo, err := s.getRepositoryByProjectSlug(t.Context(), fixture.seed.ProjectID, "copied-template")
	if err != nil || createdRepo == nil || createdRepo.Visibility != "private" || *createdRepo.LoreRepositoryID == native {
		t.Fatalf("wrong published destination: %+v %v", createdRepo, err)
	}
	fresh := filepath.Join(t.TempDir(), "fresh-clone")
	f.run(f.root, "clone", s.remoteURL(createdRepo), fresh)
	copied, err := os.ReadFile(filepath.Join(fresh, name))
	if err != nil || string(copied) != "historical" {
		t.Fatalf("fresh native clone disagrees with selected pin: %q %v", copied, err)
	}
	local := f.get(fresh, "main", false)
	if local.Latest == pin.Latest {
		t.Fatal("copied repository retained the source commit")
	}
	fixture.request(t, "PUT", sharingPath, owner, map[string]any{"enabled": false, "generation": generation}, 200)
	fixture.request(t, "GET", templatePath, visitor, nil, 404)
	list, err := fs.ReadDir(os.DirFS(scratch), ".")
	if err != nil || len(list) > 0 {
		t.Fatalf("staging not cleaned: %v, err %v", list, err)
	}
}

func TestRepositoryTemplateInitializerRejectsUnexpectedWorkspaceDirectory(t *testing.T) {
	workspace, untouched := t.TempDir(), t.TempDir()
	if err := os.Symlink(untouched, filepath.Join(workspace, "Docs")); err != nil {
		t.Fatal(err)
	}
	files := []repositoryInitialFile{{"Docs/file", []byte("starter")}}
	if err := writeRepositoryInitialFiles(workspace, files); err == nil {
		t.Fatal("initializer accepted an unexpected directory entry")
	}
	entries, err := os.ReadDir(untouched)
	if err != nil || len(entries) != 0 {
		t.Fatalf("unrelated directory changed: %v, %v", entries, err)
	}
}
