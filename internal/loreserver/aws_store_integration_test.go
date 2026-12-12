package loreserver

import (
	"bytes"
	"context"
	"crypto/rand"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestOfficialLoreAWSStoreRestart requires an empty, dedicated fixture bucket
// and four provisioned DynamoDB fixture tables. Never point it at live data.
func TestOfficialLoreAWSStoreRestart(t *testing.T) {
	s3 := os.Getenv("SOURCELAB_TEST_LORE_AWS_S3")
	dynamo := os.Getenv("SOURCELAB_TEST_LORE_AWS_DYNAMODB")
	if s3 == "" || dynamo == "" {
		t.Skip("requires disposable S3 and DynamoDB endpoints")
	}
	for _, endpoint := range []string{s3, dynamo} {
		if !strings.HasPrefix(endpoint, "http://127.0.0.1:") || !validAWSStoreEndpoint(endpoint) {
			t.Fatal("the test only accepts loopback storage fixtures")
		}
	}
	lore := os.Getenv("SOURCELAB_TEST_LORE")
	if lore == "" {
		t.Fatal("SOURCELAB_TEST_LORE is required with the storage fixture")
	}
	cfg := testConfig(t)
	cfg.AWSStore = &AWSStoreConfig{Bucket: "lore-fragments", S3Region: "us-east-1", S3Endpoint: s3, ForcePathStyle: true,
		DynamoRegion: "us-east-1", DynamoEndpoint: dynamo, Fragments: "lore-fragments", FragmentState: "lore-fragment-state", Mutable: "lore-mutable", Locks: "lore-locks"}
	cfg.LogWriter = io.Discard
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	start := func() {
		t.Helper()
		if err := s.Start(ctx); err != nil {
			t.Fatalf("start: %v\n%s", err, strings.Join(s.Logs(60), "\n"))
		}
	}
	t.Cleanup(func() { _ = s.Stop(context.Background()) })
	start()
	work := t.TempDir()
	remote := "lore://" + s.GRPCAddress() + "/sourcelab-aws-storage"
	runLore(t, lore, work, work, "repository", "create", remote)
	payload := make([]byte, 3<<20+27)
	if _, err := rand.Read(payload); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "fixture.bin"), payload, 0o600); err != nil {
		t.Fatal(err)
	}
	runLore(t, lore, work, work, "stage", "--scan", ".")
	runLore(t, lore, work, work, "commit", "S3 round trip")
	runLore(t, lore, work, work, "push")
	if err := s.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	start()
	newHome := t.TempDir()
	clone := filepath.Join(newHome, "clone")
	runLore(t, lore, newHome, newHome, "clone", remote, clone)
	got, err := os.ReadFile(filepath.Join(clone, "fixture.bin"))
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("native clone after restart: %d bytes, err=%v", len(got), err)
	}
}
