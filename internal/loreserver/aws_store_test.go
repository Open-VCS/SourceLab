package loreserver

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
)

func fixtureAWSStore() AWSStoreConfig {
	return AWSStoreConfig{
		Bucket: "lore-fragments", S3Region: "us-east-1", S3Endpoint: "https://storage.example.test", ForcePathStyle: true,
		DynamoRegion: "us-east-1", DynamoEndpoint: "http://127.0.0.1:8000",
		Fragments: "lore-fragments", FragmentState: "lore-state", Mutable: "lore-mutable", Locks: "lore-locks",
	}
}

func TestAWSStoreValidationAndRendering(t *testing.T) {
	cfg := fixtureAWSStore()
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	var rendered struct {
		Immutable struct {
			Mode  string
			Local map[string]any
		} `toml:"immutable_store"`
		Mutable struct {
			Mode  string
			Local map[string]any
		} `toml:"mutable_store"`
		Lock    struct{ Mode string } `toml:"lock_store"`
		Plugins map[string]map[string]map[string]any
	}
	body := renderConfig(Config{AWSStore: &cfg})
	if err := toml.Unmarshal([]byte(body), &rendered); err != nil {
		t.Fatal(err)
	}
	if rendered.Immutable.Mode != "aws" || rendered.Mutable.Mode != "aws" || rendered.Lock.Mode != "aws" || len(rendered.Immutable.Local) != 0 || len(rendered.Mutable.Local) != 0 {
		t.Fatalf("unexpected storage modes: %s", body)
	}
	plugin := rendered.Plugins["aws"]
	if settings := plugin["immutable_store"]; settings["s3_region"] != cfg.S3Region || settings["s3_bucket"] != cfg.Bucket || settings["s3_force_path_style"] != true || settings["dynamodb_fragment_state_table"] != cfg.FragmentState || settings["dynamodb_endpoint_url"] != cfg.DynamoEndpoint {
		t.Fatalf("immutable settings: %v", settings)
	}
	if plugin["mutable_store"]["dynamodb_table"] != cfg.Mutable || plugin["lock_store"]["dynamodb_table"] != cfg.Locks {
		t.Fatalf("mutable or lock settings: %v", plugin)
	}
	for _, ep := range []string{"http://192.0.2.1", "https://user:password@example.test", "https://example.test/path", "https://example.test?", "https://example.test#"} {
		invalid := cfg
		invalid.S3Endpoint = ep
		if err := invalid.Validate(); err == nil || strings.Contains(err.Error(), ep) {
			t.Fatalf("unexpected validation of %q: %v", ep, err)
		}
	}
	cfg.Locks = cfg.Mutable
	if err := cfg.Validate(); err == nil {
		t.Fatal("accepted duplicated table")
	}
}

func TestManagedAWSStoreCannotSwitchTargets(t *testing.T) {
	cfg := Config{DataRoot: t.TempDir()}
	if err := checkManagedStoreTarget(cfg); err != nil {
		t.Fatal(err)
	}
	local := filepath.Join(cfg.DataRoot, "stores", "mutable")
	if err := os.MkdirAll(local, 0o750); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(local, "known-store-file")
	if err := os.WriteFile(path, []byte("preserve"), 0o600); err != nil {
		t.Fatal(err)
	}
	aws := fixtureAWSStore()
	cfg.AWSStore = &aws
	if err := checkManagedStoreTarget(cfg); err == nil {
		t.Fatal("accepted change from a populated local store")
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "preserve" {
		t.Fatalf("existing local store was changed: %q, %v", b, err)
	}

	cfg.DataRoot = t.TempDir()
	if err := checkManagedStoreTarget(cfg); err != nil {
		t.Fatal(err)
	}
	if err := checkManagedStoreTarget(cfg); err != nil {
		t.Fatal(err)
	}
	aws.S3Endpoint += "/"
	aws.ForcePathStyle = false
	if err := checkManagedStoreTarget(cfg); err != nil {
		t.Fatal(err)
	}
	aws.Bucket = "other-bucket"
	if err := checkManagedStoreTarget(cfg); err == nil {
		t.Fatal("accepted changed AWS target")
	}
	cfg.AWSStore = nil
	if err := checkManagedStoreTarget(cfg); err == nil {
		t.Fatal("allowed implicit return to local storage")
	}
}
