package main

import (
	"os"
	"os/exec"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
)

func TestRepositoryAuditRetentionBrowser(t *testing.T) {
	web, script := os.Getenv("SOURCELAB_TEST_REPOSITORY_AUDIT_WEB"), os.Getenv("SOURCELAB_TEST_REPOSITORY_AUDIT_BROWSER")
	if web == "" || script == "" {
		t.Skip("requires built frontend and repository audit retention browser script")
	}
	srv, manager, _ := serveWebPolicyFixture(t, web)
	const email, password = "audit-admin@example.test", "disposable-audit-retention-browser-passphrase"
	newSessionClient(t, srv.URL).register(t, "audit-admin", email, password)
	out, err := exec.CommandContext(t.Context(), "node", script, srv.URL, email, password).CombinedOutput()
	if err != nil {
		t.Fatalf("real repository audit retention browser: %v\n%s", err, out)
	}
	t.Log(string(out))
	if got := manager.Value(instanceconfig.RepositoryAuditRetentionDaysKey); got != int64(0) {
		t.Fatalf("mobile reset did not restore indefinite retention: %v", got)
	}
}
