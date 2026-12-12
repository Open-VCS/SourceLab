package repoapi

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/store"
)

const remoteList = `{"tagName":"branchListBegin","data":{"location":"remote"}}
{"tagName":"branchListEntry","data":{"location":"remote","id":"e726318bbc3fd75ac8733a7e030cc35b","name":"main","category":"","latest":"6242277961b79bfccaef5e63d52f69dde77f615e280fb7c9d14c2dc367eb8669","stack":[],"creator":"<unknown>","created":1796659010374,"isCurrent":false,"archived":false}}
{"tagName":"branchListEnd","data":{"location":"remote","count":1}}
{"tagName":"complete","data":{"status":0,"error":{"errorCode":0,"message":"","traceLocations":[]}}}`

func TestConfirmedRemoteHeadsRejectsPartialAndLocalResults(t *testing.T) {
	got, err := confirmedRemoteHeads(parseLoreEvents(remoteList))
	if err != nil || len(got) != 1 || got[0].BranchLabel != "main" {
		t.Fatalf("stock remote listing: %v %v", got, err)
	}
	for _, raw := range []string{
		strings.ReplaceAll(remoteList, "remote", "local"),
		strings.ReplaceAll(remoteList, `"count":1`, `"count":2`),
		strings.ReplaceAll(remoteList, `"status":0`, `"status":2`),
		strings.Split(remoteList, `{"tagName":"branchListEnd"`)[0],
	} {
		if _, err := confirmedRemoteHeads(parseLoreEvents(raw)); err == nil {
			t.Fatalf("accepted unreliable result: %s", raw)
		}
	}
}

func TestNativeActivityReaderRequiresCallerAndRemoteCredential(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	id, storage := insertActiveRepository(t, db, seed, "public")
	root := t.TempDir()
	orm, err := store.OpenGORMFromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	const token = "test-secret-credential"
	fail := false
	cli := &fakeCLI{run: func(_ context.Context, dir string, offline bool, args []string) (string, error) {
		if offline || dir != filepath.Join(root, storage) || strings.Join(args, " ") != "--json --access-token "+token+" --remote branch list" {
			t.Fatalf("incorrect native read %q %t %v", dir, offline, args)
		}
		return remoteList, nil
	}}
	reader := NativeActivityReader(orm, cli, Options{Root: root, RemoteBaseURL: "lore://127.0.0.1:41337", Tokens: TokenProviderFunc(func(_ context.Context, caller string) (string, error) {
		if caller != seed.OwnerID {
			t.Fatalf("credential requested for %q", caller)
		}
		if fail {
			return "", errors.New(token)
		}
		return token, nil
	})})
	ctx := context.Background()
	heads, err := reader(ctx, seed.OwnerID, id)
	if err != nil || len(heads) != 1 {
		t.Fatalf("reader failed: %+v %v", heads, err)
	}
	if _, err := reader(ctx, seed.OutsiderID, id); err == nil || len(cli.calls) != 1 {
		t.Fatal("public stranger could establish shared baseline")
	}
	fail = true
	if _, err := reader(ctx, seed.OwnerID, id); err == nil || strings.Contains(err.Error(), token) || len(cli.calls) != 1 {
		t.Fatalf("credential failure was insecure: %v", err)
	}
}
