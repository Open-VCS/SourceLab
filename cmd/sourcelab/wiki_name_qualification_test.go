package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/lore"
	"github.com/Open-VCS/SourceLab/internal/repositorywiki"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/google/uuid"
)

// TestOfficialLoreWikiNameRequiresMatchingID qualifies the primitive needed
// to provision a native child repository. It never uses a foreign server or
// claims that SourceLab can reserve a future native suffix before provisioning.
func TestOfficialLoreWikiNameRequiresMatchingID(t *testing.T) {
	binary, server := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
	if binary == "" || server == "" {
		t.Skip("official Lore tools are not configured")
	}
	d := startMirrorInstance(t, binary, server)
	parent := d.create(t, "docs-project")
	name, ok := repositorywiki.RemoteName(parent.Native)
	if !ok {
		t.Fatal("native parent cannot furnish a wiki name")
	}
	remote := d.loreURL + "/" + name
	home := filepath.Join(t.TempDir(), "native-home")
	mirrorLogin(t, binary, t.TempDir(), home, d.ca, d.webURL, d.loreURL+"/"+parent.Native, d.owner.createManagedToken(t, "wiki-qualification"))
	cli, err := lore.Open(binary)
	if err != nil {
		t.Fatal(err)
	}
	firstID := strings.ReplaceAll(uuid.NewString(), "-", "")
	secondID := strings.ReplaceAll(uuid.NewString(), "-", "")
	check := func(dir, expected string) {
		t.Helper()
		actual, err := cli.ID(t.Context(), dir)
		if err != nil || actual != expected {
			t.Fatalf("expected exact wiki identity %s; got %s (%v)", expected, actual, err)
		}
	}
	first := t.TempDir()
	mirrorCLI(t, binary, first, home, d.ca, "repository", "create", "--id", firstID, remote)
	check(first, firstID)
	other := t.TempDir()
	out, err := e2eLoreRunErr(binary, other, home, d.ca, "repository", "create", "--id", secondID, remote)
	if err == nil {
		if actual, err := cli.ID(t.Context(), other); err != nil || actual != firstID {
			t.Fatalf("stock Lore remapped an occupied wiki name to a different ID: %s (%v), output %s", actual, err, out)
		}
		// Some versions may open the existing repository. A SourceLab
		// provisioner must reject the mismatched receipt even then.
	}
	recovery := t.TempDir()
	mirrorCLI(t, binary, recovery, home, d.ca, "repository", "create", "--id", firstID, remote)
	check(recovery, firstID)

	// Publish an explicit companion binding in the fixture rather than
	// inferring permissions from the name that stock Lore used to create it.
	db, err := store.Open(t.Context(), "sqlite://"+d.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.ExecContext(t.Context(), `INSERT INTO repository_wikis
		(repository_id,lore_id,remote_name,storage_id,state,created_at) VALUES (?,?,?,?,'active',1)`,
		parent.ID, firstID, name, uuid.NewString()); err != nil {
		t.Fatal(err)
	}
	mirrorWrite(t, filepath.Join(first, "Home.md"), []byte("# Native wiki fixture\n"))
	mirrorCLI(t, binary, first, home, d.ca, "stage", "Home.md")
	mirrorCLI(t, binary, first, home, d.ca, "commit", "Write a private wiki fixture")
	mirrorCLI(t, binary, first, home, d.ca, "push")
	list := mirrorCLI(t, binary, t.TempDir(), home, d.ca, "repository", "list", d.loreURL)
	if !strings.Contains(list, parent.Native) || strings.Contains(list, name) {
		t.Fatal("native enumeration did not separate the parent from the hidden wiki fixture")
	}
	clone := filepath.Join(t.TempDir(), "wiki-clone")
	mirrorCLI(t, binary, t.TempDir(), home, d.ca, "clone", remote, clone)
	check(clone, firstID)
	if contents, err := os.ReadFile(filepath.Join(clone, "Home.md")); err != nil || string(contents) != "# Native wiki fixture\n" {
		t.Fatal("exact wiki clone did not preserve the fixture page")
	}
	outsider := newSessionClient(t, d.webURL)
	outsiderID := outsider.register(t, "wikioutsider", "wikioutsider@fixture.test", "disposable-strong-password")
	outsiderHome := filepath.Join(t.TempDir(), "outsider")
	mirrorLogin(t, binary, t.TempDir(), outsiderHome, d.ca, d.webURL, d.loreURL, outsider.createManagedToken(t, "wiki-outsider"))
	deny := func(dir, identity string, args ...string) {
		t.Helper()
		output, err := e2eLoreRunErr(binary, dir, identity, d.ca, args...)
		if err == nil || !loreAuthorizationDenied(output) && !strings.Contains(strings.ToLower(output), "not found") {
			t.Fatalf("expected native denial for %s: %v (%s)", args[0], err, output)
		}
	}
	deny(t.TempDir(), outsiderHome, "clone", remote, filepath.Join(t.TempDir(), "denied"))
	status, body := d.owner.request(t, http.MethodPost, "/api/v1/repos/"+parent.ID+"/collaborators",
		map[string]string{"user_id": outsiderID, "role": "read"})
	var collaborator struct{ ID string }
	if status != http.StatusCreated || json.Unmarshal(body, &collaborator) != nil || collaborator.ID == "" {
		t.Fatalf("cannot grant fixture reader: %d %s", status, body)
	}
	readerCopy := filepath.Join(t.TempDir(), "reader")
	mirrorCLI(t, binary, t.TempDir(), outsiderHome, d.ca, "clone", remote, readerCopy)
	mirrorWrite(t, filepath.Join(readerCopy, "Home.md"), []byte("# Reader becomes a writer\n"))
	mirrorCLI(t, binary, readerCopy, outsiderHome, d.ca, "stage", "Home.md")
	mirrorCLI(t, binary, readerCopy, outsiderHome, d.ca, "commit", "Edit after permission change")
	deny(readerCopy, outsiderHome, "push")
	if _, err := db.ExecContext(t.Context(), "UPDATE repository_collaborators SET role='write' WHERE id=?", collaborator.ID); err != nil {
		t.Fatal(err)
	}
	mirrorCLI(t, binary, readerCopy, outsiderHome, d.ca, "push")
	if _, err := db.ExecContext(t.Context(), "UPDATE repositories SET archived=TRUE WHERE id=?", parent.ID); err != nil {
		t.Fatal(err)
	}
	mirrorWrite(t, filepath.Join(readerCopy, "Home.md"), []byte("# This change must stay local\n"))
	mirrorCLI(t, binary, readerCopy, outsiderHome, d.ca, "stage", "Home.md")
	mirrorCLI(t, binary, readerCopy, outsiderHome, d.ca, "commit", "Archive must prevent publication")
	deny(readerCopy, outsiderHome, "push")
	mirrorCLI(t, binary, t.TempDir(), outsiderHome, d.ca, "clone", remote, filepath.Join(t.TempDir(), "archived-wiki"))
	deny(t.TempDir(), home, "repository", "delete", remote)
	if _, err := db.ExecContext(t.Context(), "UPDATE repository_wikis SET state='disabled' WHERE repository_id=?", parent.ID); err != nil {
		t.Fatal(err)
	}
	deny(t.TempDir(), home, "clone", remote, filepath.Join(t.TempDir(), "disabled-wiki"))
	status, body = d.owner.request(t, http.MethodDelete, "/api/v1/repos/"+parent.ID, map[string]string{"confirm": "docs-project"})
	if status != http.StatusConflict || !strings.Contains(string(body), "bound native wiki") {
		t.Fatalf("parent deletion was not blocked while the wiki was disabled: %d %s", status, body)
	}
	if _, err := db.ExecContext(t.Context(), "UPDATE repository_wikis SET state='active' WHERE repository_id=?", parent.ID); err != nil {
		t.Fatal(err)
	}
	mirrorCLI(t, binary, t.TempDir(), home, d.ca, "clone", remote, filepath.Join(t.TempDir(), "restored-wiki"))
}
