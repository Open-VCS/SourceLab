package main

import (
	"errors"
	"io"
	"path/filepath"
	"testing"
)

func TestPackageS3ProbeRequiresExplicitWriteApproval(t *testing.T) {
	t.Setenv("SOURCELAB_CONFIG_FILE", filepath.Join(t.TempDir(), "sourcelab.toml"))
	if err := run(t.Context(), []string{"probe-package-s3"}, io.Discard, io.Discard); !errors.Is(err, errUsage) {
		t.Fatalf("missing write confirmation: %v", err)
	}
	if err := run(t.Context(), []string{"probe-package-s3", "--confirm-write"}, io.Discard, io.Discard); err == nil {
		t.Fatal("probe used unconfigured or implicit S3 storage")
	}
}
