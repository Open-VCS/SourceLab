package instanceconfig

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadOnlyEnvironmentOverridesFile(t *testing.T) {
	config := filepath.Join(t.TempDir(), "sourcelab.toml")
	if err := os.WriteFile(config, []byte("[instance]\nread_only = false\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SOURCELAB_READ_ONLY", "true")
	m, err := Open(config, Options{ReadOnly: true, Validate: ValidateRuntime})
	if err != nil {
		t.Fatal(err)
	}
	if !m.ReadOnlyMode() || !CIRunnerClaimsPaused(m) || !ManagedMirrorsPaused(m) || !WebhookDeliveryPaused(m) || WebhookDeliveryPauseReason(m) != "instance_read_only" {
		t.Fatal("environment override did not freeze the instance and its repository workers")
	}
}
