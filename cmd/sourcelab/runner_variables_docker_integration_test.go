package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/civariable"
	"github.com/Open-VCS/sourcelab-runner/pipeline"
)

const (
	dockerVariableMasked = "dummy-docker-mask-fixture"
	dockerVariableLine   = "dummy-docker-file-line"
	dockerVariableHidden = "dummy-visible-input/private"
)

const dockerVariablesPlan = `version: 1
steps:
  - - /bin/sh
    - -ec
    - |
      test "$(cat proof-input.txt)" = "pinned variable fixture"
      test "$VISIBLE_INPUT" = "dummy-visible-input"
      test "$EXPANDED_INPUT" = 'dummy-visible-input/$literal'
      test "$MASKED_INPUT" = "` + dockerVariableMasked + `"
      printf '%s\n' "$MASKED_INPUT"
      if test -z "${PROTECTED_FILE+x}"; then
        test -z "${HIDDEN_EXPANDED+x}"
        printf 'verified unprotected variable job\n'
        exit
      fi
      case "$PROTECTED_FILE" in /tmp/*) ;; *) exit 1 ;; esac
      test "$(stat -c %a "$PROTECTED_FILE")" = 600
      test "$(stat -c %a "$(dirname "$PROTECTED_FILE")")" = 700
      test "$(cat "$PROTECTED_FILE")" = "$(printf '%s\n%s' '` + dockerVariableLine + `' 'second dummy fixture line')"
      test "$HIDDEN_EXPANDED" = "` + dockerVariableHidden + `"
      head -n 1 "$PROTECTED_FILE"
      printf '%s\n' "$HIDDEN_EXPANDED"
      printf 'verified protected variable job\n'
`

func TestSharedDockerVariablePlanParses(t *testing.T) {
	if _, err := pipeline.Parse([]byte(dockerVariablesPlan)); err != nil {
		t.Fatalf("invalid pinned Docker variable plan: %v", err)
	}
}

// Runs the shipped Runner and effective production Docker workload, not a
// hand-crafted lease client and not Runner-internal pre-injected inputs.
func TestOfficialSharedRunnerRealDockerVariables(t *testing.T) {
	runner := os.Getenv("SOURCELAB_TEST_VARIABLE_DOCKER_RUNNER")
	if runner == "" {
		t.Skip("requires the hosted real Docker CI/CD variable fixture")
	}
	image, root := os.Getenv("SOURCELAB_TEST_SHARED_DOCKER_IMAGE"), os.Getenv("SOURCELAB_TEST_SHARED_CREDENTIAL_ROOT")
	lore, daemon := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
	docker, err := exec.LookPath("docker")
	if err != nil || image == "" || root == "" || lore == "" || daemon == "" {
		t.Fatal("opted-in variable proof requires Docker, its pinned image, stock Lore and a private no-swap tmpfs")
	}
	t.Setenv("NO_PROXY", "localhost,127.0.0.1,::1")
	t.Setenv("no_proxy", "localhost,127.0.0.1,::1")
	d := startMirrorInstanceWithAuth(t, lore, daemon, true)
	repo := d.create(t, "shared-docker-variables")
	d.seed(t, repo, "proof-input.txt", []byte("pinned variable fixture\n"))
	pin := d.seed(t, repo, ".sourcelab-ci.yml", []byte(dockerVariablesPlan))

	roots, err := os.ReadFile(d.ca)
	if err != nil {
		t.Fatal(err)
	}
	authRoot, err := os.ReadFile(d.authCA)
	if err != nil {
		t.Fatal(err)
	}
	roots = append(roots, authRoot...)
	nativeCA := filepath.Join(t.TempDir(), "native-ca.pem")
	mirrorWrite(t, nativeCA, roots)
	remote, home := d.loreURL+"/"+repo.Native, t.TempDir()
	mirrorLogin(t, lore, t.TempDir(), home, nativeCA, d.authURL, remote, d.owner.createManagedToken(t, "variable-fixture-owner"))
	branch := mirrorField(t, mirrorCLI(t, lore, t.TempDir(), home, nativeCA, "repository", "info", remote), "repositoryData", "defaultBranch")

	repoPath := "/api/v1/repos/" + repo.ID
	definitions := []civariable.Definition{
		{Key: "VISIBLE_INPUT", Kind: civariable.KindVariable, Visibility: civariable.Visible, Value: "dummy-visible-input"},
		{Key: "EXPANDED_INPUT", Kind: civariable.KindVariable, Visibility: civariable.Visible, Expand: true, Value: "${VISIBLE_INPUT}/$$literal"},
		{Key: "MASKED_INPUT", Kind: civariable.KindVariable, Visibility: civariable.Masked, Value: dockerVariableMasked},
		{Key: "PROTECTED_FILE", Kind: civariable.KindFile, Visibility: civariable.Hidden, Protected: true, Value: dockerVariableLine + "\nsecond dummy fixture line\n"},
		{Key: "HIDDEN_EXPANDED", Kind: civariable.KindVariable, Visibility: civariable.Hidden, Protected: true, Expand: true, Value: "${VISIBLE_INPUT}/private"},
	}
	for _, def := range definitions {
		status, raw := d.owner.request(t, http.MethodPut, repoPath+"/ci-variables/"+def.Key, map[string]any{
			"kind": def.Kind, "visibility": def.Visibility, "value": def.Value, "protected": def.Protected, "expand": def.Expand,
		})
		var view civariable.View
		if status != http.StatusOK || json.Unmarshal(raw, &view) != nil || view.Key != def.Key ||
			(view.Value == nil) != (def.Visibility == civariable.Hidden) {
			t.Fatalf("variable fixture save for %s failed or returned an unexpected value field (HTTP %d)", def.Key, status)
		}
	}

	var credentials struct{ Token string }
	drillJSON(t, d.owner, http.MethodPost, repoPath+"/ci-shared-runners", map[string]any{
		"name": "variable proof runner", "executor": "docker", "os": "linux", "arch": runtime.GOARCH, "run_untagged": true, "expires_in_days": 1,
	}, &credentials, http.StatusCreated)
	if credentials.Token == "" {
		t.Fatal("fixture runner registration returned no credential")
	}
	var manual struct{ ID string }
	drillJSON(t, d.owner, http.MethodPost, repoPath+"/ci-pipelines", map[string]string{
		"branch_id": branch, "revision": pin, "executor": "docker",
	}, &manual, http.StatusCreated)
	if manual.ID == "" {
		t.Fatal("manual variable fixture returned no run ID")
	}

	state, _ := startSharedExecutorProofWorker(t, d, runner, lore, root, credentials.Token, roots, fmt.Sprintf(`
docker_binary = %q
image = %q
poll_interval_seconds = 2
cpus = 1
memory_mib = 512
work_mib = 128
timeout_seconds = 60
`, docker, image))
	requireDockerVariableRun(t, d, repoPath, state, manual.ID, pin, "verified unprotected variable job", 1)

	workspace := filepath.Join(t.TempDir(), "clone")
	mirrorCLI(t, lore, t.TempDir(), home, nativeCA, "clone", remote, workspace)
	mirrorCLI(t, lore, workspace, home, nativeCA, "--remote", "branch", "protect", branch)
	scheduled := forceVariableScheduleOccurrence(t, d, repoPath, repo.ID, branch)
	requireDockerVariableRun(t, d, repoPath, state, scheduled, pin, "verified protected variable job", 3)
}

func requireDockerVariableRun(t *testing.T, d mirrorInstance, repoPath, state, id, pin, marker string, masks int) {
	t.Helper()
	deadline := time.Now().Add(100 * time.Second)
	for time.Now().Before(deadline) {
		var runs []struct{ ID, State, Revision string }
		drillJSON(t, d.owner, http.MethodGet, repoPath+"/ci-pipelines", nil, &runs, http.StatusOK)
		for _, run := range runs {
			if run.ID != id {
				continue
			}
			if run.Revision != pin {
				t.Fatal("variable run was not tied to the exact native revision")
			}
			switch run.State {
			case "failure", "cancelled":
				t.Fatalf("real Docker variable run ended in %s before %s", run.State, marker)
			case "success":
				verifyDockerVariableLog(t, state, id, marker, masks)
				return
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("real Docker variable run did not finish at %s", marker)
}

func verifyDockerVariableLog(t *testing.T, state, id, marker string, masks int) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(state, "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		raw, err := os.ReadFile(file)
		var receipt struct {
			ID string `json:"delivery_id"`
		}
		if err != nil || json.Unmarshal(raw, &receipt) != nil || receipt.ID != id {
			continue
		}
		raw, err = os.ReadFile(strings.TrimSuffix(file, ".json") + ".log")
		output := string(raw)
		if err != nil || !strings.Contains(output, marker) || strings.Count(output, "[MASKED]") != masks ||
			strings.Contains(output, dockerVariableMasked) || strings.Contains(output, dockerVariableLine) || strings.Contains(output, dockerVariableHidden) {
			t.Fatalf("exact Runner log missed %s or did not mask its dummy inputs", marker)
		}
		return
	}
	t.Fatal("Runner reported success without a matching local receipt")
}
