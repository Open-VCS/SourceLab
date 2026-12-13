package mirrorjob

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestLoreMirrorURLBindsImmutableIdentity(t *testing.T) {
	id := strings.Repeat("1", 32)
	for _, candidate := range []string{
		"lores://native.example:41337",
		"lores://native.example:41337/",
		"lores://NATIVE.example:41337/" + id,
	} {
		full, origin, err := loreURL(candidate, id)
		if err != nil || origin != "lores://native.example:41337" || full != origin+"/"+id {
			t.Errorf("valid origin not canonicalized: %q", candidate)
		}
	}
	for _, candidate := range []string{
		"https://native.example", "lore://native.example",
		"lores://wrong@native.example", "lores://native.example:99999",
		"lores://native.example/" + strings.Repeat("2", 32),
		"lores://native.example/%2e/" + id, "lores://native.example?next=elsewhere",
		"lores://native.example/#", "lores://native.example/" + id + "/",
	} {
		if _, _, err := loreURL(candidate, id); err == nil {
			t.Errorf("unsafe origin accepted: %q", candidate)
		}
	}
}

func TestLoreMirrorRejectsPersonalAndWrongHostCredentialsBeforeOpening(t *testing.T) {
	jwt := func(jti, domain string) string {
		return "e30." + base64.RawURLEncoding.EncodeToString([]byte(`{"jti":"`+jti+`","root_domains":["`+domain+`"]}`)) + ".e30"
	}
	for _, jti := range []string{"repo_disposable", "repow_disposable"} {
		if !scopedLoreToken(jwt(jti, "native.example"), "native.example") {
			t.Fatalf("scoped credential structure was not recognized: %s", jti)
		}
	}
	for _, token := range []string{jwt("personal", "native.example"), jwt("repow_disposable", "other.example"), "not-a-jwt"} {
		config := LoreRemote{URL: "lores://native.example", Branch: strings.Repeat("1", 32),
			RepositoryID: strings.Repeat("2", 32), Token: token}
		if _, _, err := OpenLoreEndpoint(context.Background(), t.TempDir(), "/nonexistent", config); err == nil ||
			!strings.Contains(err.Error(), "repository-scoped JWT issued for") || strings.Contains(err.Error(), token) {
			t.Fatal("credential was not rejected before opening the endpoint")
		}
	}
}

func TestNativeMirrorReadsOneVerifiedCheckoutAndCleansFailedPin(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a Unix shell CLI fixture")
	}
	root := t.TempDir()
	binary := filepath.Join(root, "lore")
	script := `#!/bin/sh
set -eu
while [ "$#" -gt 0 ]; do
  case "$1" in
    repository)
      [ "$2" = dump ]; [ "$3" = --revision ]; pin=$4
      printf 'dump\n' >> "$CALLS"
      printf '{"tagName":"repositoryDumpBegin","data":{"revision":"%s"}}\n' "$pin"
      printf '%s\n' '{"tagName":"repositoryStateDumpNode","data":{"name":"a.txt","typeData":"addr a","size":3}}'
      printf '%s\n' '{"tagName":"repositoryStateDumpNode","data":{"name":"b.txt","typeData":"addr b","size":3}}'
      printf '%s\n' '{"tagName":"repositoryDumpEnd","data":{}}'
      break;;
    clone)
      printf 'clone\n' >> "$CALLS"
      [ "$4" = --offline ]; [ "$5" = --revision ]; pin=${6#*@}
      mkdir -p "$3/.lore"
      printf 'remote_url = "%s"\n' "$2" > "$3/.lore/config.toml"
      printf '%s' "$pin" > "$3/.lore/pin"
      printf abc > "$3/a.txt"
      if [ "$pin" = "$BAD_PIN" ]; then printf truncated > "$3/b.txt"; else printf def > "$3/b.txt"; fi
      printf '{"tagName":"repositoryCloneBegin","data":{"repository":"%s","revision":"%s"}}\n' "$REPO" "$pin"
      printf '{"tagName":"repositoryCloneEnd","data":{"revision":"%s"}}\n' "$pin"
      break;;
    status)
      printf 'status\n' >> "$CALLS"
      pin=$(cat .lore/pin)
      printf '{"tagName":"repositoryStatusRevision","data":{"branch":"%s","revision":"%s","revisionLocal":"%s","revisionStaged":"%s"}}\n' "$BRANCH" "$pin" "$pin" "$ZERO"
      break;;
    file) exit 1;;
  esac
  shift
done
printf '%s\n' '{"tagName":"complete","data":{"status":0}}'
`
	if err := os.WriteFile(binary, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	id, branch := strings.Repeat("1", 32), strings.Repeat("2", 32)
	first, bad := strings.Repeat("a", 64), strings.Repeat("b", 64)
	logPath := filepath.Join(root, "calls")
	origin := "lores://native.example:41337"
	env := []string{"PATH=/usr/bin:/bin", "CALLS=" + logPath, "REPO=" + id, "BRANCH=" + branch, "ZERO=" + loreZero, "BAD_PIN=" + bad}
	endpoint := &loreEndpoint{
		root: root, probe: root, binary: binary, origin: origin, url: origin + "/" + id,
		remote: LoreRemote{Branch: branch, RepositoryID: id}, env: env, tokenEnv: env,
	}
	got, err := endpoint.snapshot(t.Context(), first)
	if err != nil || got.Revision != first || len(got.Files) != 2 {
		t.Fatalf("pinned snapshot: %v, %v", got, err)
	}
	for i, want := range []string{"abc", "def"} {
		actual, err := os.ReadFile(got.Files[i].DiskPath)
		if err != nil || string(actual) != want {
			t.Fatalf("file %d differs: %q, %v", i, actual, err)
		}
	}
	calls, err := os.ReadFile(logPath)
	if err != nil || string(calls) != "dump\nclone\nstatus\n" {
		t.Fatalf("snapshot must use one clone, not per-file commands: %q, %v", calls, err)
	}
	if _, err := endpoint.snapshot(t.Context(), bad); err == nil {
		t.Fatal("incomplete snapshot accepted")
	}
	remaining, err := filepath.Glob(filepath.Join(root, "snapshot-*"))
	if err != nil || len(remaining) != 1 {
		t.Fatalf("failed snapshot checkout not cleaned up: %v, %v", remaining, err)
	}
	if cached, err := endpoint.snapshot(t.Context(), first); err != nil || cached != got {
		t.Fatalf("failed snapshot replaced the verified snapshot: %v, %v", cached, err)
	}
	if _, err := got.DigestContext(t.Context()); err != nil {
		t.Fatalf("verified snapshot no longer usable after failed pin: %v", err)
	}
}
