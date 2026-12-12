package main

import (
	"fmt"
	"os"
	"testing"
)

// TestOfficialSharedRunnerRealKubernetes is opted in only by the hosted fixture
// that provisions its own restricted namespace and sandbox. The runner uses the
// fixture controller credential; the build gets only the verified source tree.
func TestOfficialSharedRunnerRealKubernetes(t *testing.T) {
	runnerBin := os.Getenv("VERSIONLAB_TEST_KUBERNETES_SHARED_RUNNER")
	if runnerBin == "" {
		t.Skip("requires the real disposable Kubernetes Runner fixture")
	}
	env := func(key string) string {
		t.Helper()
		// The pinned Runner proof script writes these compatibility variables.
		value := os.Getenv("SOURCELAB_PROOF_" + key)
		if value == "" {
			t.Fatalf("disposable Kubernetes fixture did not provide %s", key)
		}
		return value
	}
	runOfficialSharedExecutor(t, runnerBin, "kubernetes", "amd64", fmt.Sprintf(`
executor = "kubernetes"
image = %q
cpus = 1
memory_mib = 768
work_mib = 256
timeout_seconds = 120
[kubernetes]
api_origin = %q
ca_file = %q
token_file = %q
namespace = %q
service_account = "ci-workload"
runtime_class = %q
node_pool = %q
ephemeral_mib = 128
temp_mib = 32
source_archive_mib = 128
source_file_mib = 64
source_entries = 1024
`, env("IMAGE"), env("ORIGIN"), env("CA_FILE"), env("TOKEN_FILE"),
		env("NAMESPACE"), env("RUNTIMECLASS"), env("NODE_POOL")), false)
}
