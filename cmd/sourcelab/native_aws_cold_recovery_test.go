//go:build linux

package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"

	appconfig "github.com/Open-VCS/SourceLab/config"
)

type coldReply struct {
	Phase, S3, DDB, Access, Secret, Archive string
	Objects                                 int
	Rows                                    map[string]int
}

func coldEndpoint(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" {
		return false
	}
	port, err := strconv.ParseUint(u.Port(), 10, 16)
	return err == nil && port >= 1024 && raw == fmt.Sprintf("http://127.0.0.1:%d", port)
}

func TestColdStoreEndpointFence(t *testing.T) {
	for _, v := range []string{"https://s3.amazonaws.com", "http://127.0.0.1", "http://user@127.0.0.1:1234", "http://127.0.0.1:1234/path", "http://localhost:1234", "http://127.0.0.1:1234?x", "http://127.0.0.1:0", "http://127.0.0.1:443", "http://127.0.0.1:65536", "http://127.0.0.1:bad"} {
		if coldEndpoint(v) {
			t.Fatal("accepted nonfixture endpoint", v)
		}
	}
	if !coldEndpoint("http://127.0.0.1:1234") {
		t.Fatal("rejected fixture endpoint")
	}
}

// This is not an operator backup tool: only locally generated credentials,
// two freshly provisioned emulator processes, and test-private directories.
func TestNativeAWSColdRecovery(t *testing.T) {
	if os.Getenv("SOURCELAB_TEST_NATIVE_AWS_COLD") != "1" {
		t.Skip("opt-in hosted native object-store recovery drill")
	}
	binary := os.Getenv("SOURCELAB_TEST_COLD_BINARY")
	if !filepath.IsAbs(binary) {
		t.Fatal("real absolute SourceLab binary required")
	}
	stock := restoreDrillLore{os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER"), appconfig.LoreVersion()}
	stock.verify(t, "native cold recovery")
	controller := exec.Command("python3", "../../scripts/native_lore_cold_fixture.py")
	controller.Env = []string{"PATH=" + os.Getenv("PATH"), "SOURCELAB_TEST_RUSTFS=" + os.Getenv("SOURCELAB_TEST_RUSTFS")}
	controller.Stderr = os.Stderr
	command, err := controller.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	result, err := controller.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = controller.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		command.Close()
		if err := controller.Wait(); err != nil {
			t.Errorf("emulator controller: %v", err)
		}
	})
	stream := json.NewDecoder(result)
	phase := func(want string) coldReply {
		t.Helper()
		var r coldReply
		if err := stream.Decode(&r); err != nil || r.Phase != want {
			t.Fatalf("emulator phase %s failed: %v", want, err)
		}
		return r
	}
	send := func(v string) {
		t.Helper()
		if _, err := io.WriteString(command, v+"\n"); err != nil {
			t.Fatal(err)
		}
	}
	setup := phase("source")
	if !coldEndpoint(setup.S3) || !coldEndpoint(setup.DDB) || setup.S3 == setup.DDB || setup.Access != "sourcelabcoldlocal" || len(setup.Secret) != 48 {
		t.Fatal("not an isolated fixture")
	}
	web, lore, health := freePort(t), freePort(t), freePort(t)
	for web == lore {
		lore = freePort(t)
	}
	for health == web || health == lore {
		health = freePort(t)
	}
	configure := func() restoreDrillSite {
		t.Helper()
		s := newRestoreDrillSiteWithLore(t, stock, web, lore, health)
		cfg, err := os.ReadFile(s.config)
		if err != nil {
			t.Fatal(err)
		}
		cfg = append(cfg, fmt.Sprintf(`
[lore_storage]
backend = "aws"
s3_bucket = "lore-cold-test"
s3_region = "us-east-1"
s3_endpoint = %q
s3_force_path_style = true
dynamodb_region = "us-east-1"
dynamodb_endpoint = %q
fragments_table = "cold-fragments"
fragment_state_table = "cold-state"
mutable_table = "cold-mutable"
locks_table = "cold-locks"
`, setup.S3, setup.DDB)...)
		mirrorWrite(t, s.config, cfg)
		awsDir := filepath.Join(s.root, "home", ".aws")
		if err := os.MkdirAll(awsDir, 0700); err != nil {
			t.Fatal(err)
		}
		mirrorWrite(t, filepath.Join(awsDir, "credentials"), []byte(fmt.Sprintf("[default]\naws_access_key_id=%s\naws_secret_access_key=%s\n", setup.Access, setup.Secret)))
		return s
	}
	source, target := configure(), configure()
	stopSource := source.start(t, binary)
	owner, other := newSessionClient(t, source.webURL), newSessionClient(t, source.webURL)
	owner.register(t, "coldowner", "owner@example.test", "disposable-password-123")
	other.register(t, "coldoutsider", "other@example.test", "other-disposable-password-123")
	var team, project struct{ ID string }
	var repo mirrorRepo
	drillJSON(t, owner, "POST", "/api/v1/teams", map[string]string{"name": "Cold drill", "slug": "cold-drill"}, &team, 201)
	drillJSON(t, owner, "POST", "/api/v1/teams/"+team.ID+"/projects", map[string]string{"name": "Cold project", "slug": "cold-project"}, &project, 201)
	drillJSON(t, owner, "POST", "/api/v1/projects/"+project.ID+"/repos", map[string]string{"slug": "cold-repo", "visibility": "private"}, &repo, 201)
	api := "/api/v1/repos/" + repo.ID
	drillJSON(t, other, "GET", api, nil, nil, 404)
	const file = "payload.bin"
	seed := func() ([]byte, string) {
		t.Helper()
		payload := make([]byte, 65536)
		if _, err := rand.Read(payload); err != nil {
			t.Fatal(err)
		}
		mirrorWrite(t, filepath.Join(workspaceFor(t, source.db, source.workspaces, repo.ID), file), payload)
		var commit struct{ Revision string }
		drillJSON(t, owner, "POST", api+"/commit", map[string]any{"message": "Cold witness", "files": []string{file}}, &commit, 200)
		if len(commit.Revision) != 64 {
			t.Fatal("missing source revision")
		}
		return payload, commit.Revision
	}
	oldBytes, pin := seed()
	headBytes, head := seed()
	if pin == head {
		t.Fatal("pin and head are identical")
	}
	ownerToken := owner.createManagedToken(t, "cold owner")
	_, outsiderToken := other.createManagedTokenWithScopes(t, "cold nonmember", "lore:read")
	remote := source.loreURL + "/" + repo.Native
	open := func(s restoreDrillSite) (string, func(string, ...string) string) {
		t.Helper()
		home, root := t.TempDir(), t.TempDir()
		if out, err := s.native(t, stock.cli, root, home, ownerToken, "auth", "login", remote, "--token-type", "lore", "--auth-url", s.webURL, "--no-browser"); err != nil {
			t.Fatalf("fixture owner login: %v %s", err, out)
		}
		return root, func(dir string, args ...string) string {
			t.Helper()
			out, err := s.native(t, stock.cli, dir, home, "", args...)
			if err != nil {
				t.Fatalf("fixture Lore %s: %v %s", args[0], err, out)
			}
			return out
		}
	}
	sourceRoot, native := open(source)
	sourceClone := filepath.Join(sourceRoot, "before")
	native(sourceRoot, "clone", remote, sourceClone)
	native(sourceClone, "lock", "acquire", file)
	lock := func(out string) string {
		t.Helper()
		if mirrorField(t, out, "lockFileQuery", "path") != file {
			t.Fatal("wrong locked path")
		}
		return mirrorField(t, out, "lockFileQuery", "owner")
	}
	lockOwner := lock(native(sourceClone, "lock", "query", "--path", file))
	stopSource()
	if t.Failed() {
		t.Fatal("will not copy unquiesced fixture")
	}
	// Restore the operator's separate SQLite database, keys and native target
	// marker to a new root, never by editing a marker or changing store identity.
	copyFile := func(src, dst string) {
		t.Helper()
		data, err := os.ReadFile(src)
		if err != nil {
			t.Fatal(err)
		}
		mirrorWrite(t, dst, data)
	}
	copyFile(source.db, target.db)
	copyFile(source.key, target.key)
	if info, err := os.Stat(source.db + "-wal"); err == nil && info.Size() > 0 {
		copyFile(source.db+"-wal", target.db+"-wal")
	} else if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	for _, dirs := range [][2]string{{source.lore, target.lore}, {source.workspaces, target.workspaces}} {
		if err := filepath.WalkDir(dirs[0], func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(dirs[0], path)
			if err != nil {
				return err
			}
			dest := filepath.Join(dirs[1], rel)
			if d.IsDir() {
				return os.Mkdir(dest, 0700)
			}
			if !d.Type().IsRegular() {
				return fmt.Errorf("unexpected fixture file type: %s", rel)
			}
			copyFile(path, dest)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	marker := filepath.Join(target.lore, ".aws-store-target")
	if drillArchiveDigest(t, marker) != drillArchiveDigest(t, filepath.Join(source.lore, ".aws-store-target")) {
		t.Fatal("target identity not preserved")
	}
	send("cold-restore")
	restored := phase("recovered")
	if restored.Objects < 1 || len(restored.Rows) != 4 || len(restored.Archive) != 64 {
		t.Fatal("missing physical store proof")
	}
	stopTarget := target.start(t, binary)
	drillJSON(t, other, "GET", api, nil, nil, 404)
	dir, run := open(target)
	deniedHome := t.TempDir()
	out, denial := target.native(t, stock.cli, dir, deniedHome, outsiderToken, "auth", "login", remote, "--token-type", "lore", "--auth-url", target.webURL, "--no-browser")
	if denial == nil {
		out, denial = target.native(t, stock.cli, dir, deniedHome, "", "clone", remote, filepath.Join(dir, "denied"), "--revision", pin)
	}
	if denial == nil || !drillNativeDenied(out) {
		t.Fatalf("nonmember was not denied on the restored native repo: %v", denial)
	}
	clone := func(name, rev string, payload []byte) string {
		t.Helper()
		checkout := filepath.Join(dir, name)
		run(dir, "clone", remote, checkout, "--revision", rev)
		data, err := os.ReadFile(filepath.Join(checkout, file))
		if err != nil || !bytes.Equal(data, payload) || mirrorField(t, run(checkout, "--offline", "history", "--oneline", "1"), "revisionHistoryEntry", "revision") != rev {
			t.Fatalf("restored native bytes/revision mismatch for %s", name)
		}
		return checkout
	}
	clone("recovered-pin", pin, oldBytes)
	clone("recovered-head", head, headBytes)
	live := filepath.Join(dir, "writer")
	run(dir, "clone", remote, live)
	if got := mirrorField(t, run(live, "--offline", "history", "--oneline", "1"), "revisionHistoryEntry", "revision"); got != head {
		t.Fatal("branch head changed")
	}
	if got := lock(run(live, "lock", "query", "--path", file)); got != lockOwner {
		t.Fatal("native lock owner changed")
	}
	run(live, "lock", "release", file)
	next := []byte("new write into recovered object stores\x00")
	mirrorWrite(t, filepath.Join(live, file), next)
	run(live, "stage", file)
	run(live, "commit", "Post-recovery witness")
	run(live, "push")
	rev := mirrorField(t, run(live, "--offline", "history", "--oneline", "1"), "revisionHistoryEntry", "revision")
	if len(rev) != 64 || rev == head || rev == pin {
		t.Fatal("post-recovery push did not advance")
	}
	clone("after-write", rev, next)
	clone("prior-head", head, headBytes)
	clone("prior-pin", pin, oldBytes)
	stopTarget()
	if t.Failed() {
		t.Fatal("target did not stop cleanly")
	}
	send("done")
	phase("done")
	t.Logf("restored fresh emulator stores with %d S3 objects and four DynamoDB tables (%v); historical pin %s (%x), independent head %s (%x), prior lock owner and private access, fresh push %s, unchanged rollback archive %s", restored.Objects, restored.Rows, pin, sha256.Sum256(oldBytes), head, sha256.Sum256(headBytes), rev, restored.Archive)
}
