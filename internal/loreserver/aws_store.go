package loreserver

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// AWSStoreConfig selects the AWS plugin embedded in the official Lore release
// distribution. Credentials are resolved by Lore, never rendered into TOML.
type AWSStoreConfig struct {
	Bucket, S3Region, S3Endpoint             string
	ForcePathStyle                           bool
	DynamoRegion, DynamoEndpoint             string
	Fragments, FragmentState, Mutable, Locks string
}

var (
	bucketName = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)
	regionName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
	tableName  = regexp.MustCompile(`^[a-zA-Z0-9_.-]{3,255}$`)
)

func (c AWSStoreConfig) Validate() error {
	if !bucketName.MatchString(c.Bucket) || strings.Contains(c.Bucket, "..") || net.ParseIP(c.Bucket) != nil {
		return errors.New("lore_storage.s3_bucket must be an S3 bucket name, not a URL or path")
	}
	for _, field := range []struct{ key, value string }{
		{"s3_region", c.S3Region}, {"dynamodb_region", c.DynamoRegion},
	} {
		if !regionName.MatchString(field.value) {
			return fmt.Errorf("lore_storage.%s must specify a region", field.key)
		}
	}
	for _, field := range []struct{ key, value string }{
		{"s3_endpoint", c.S3Endpoint}, {"dynamodb_endpoint", c.DynamoEndpoint},
	} {
		if field.value == "" {
			continue
		}
		if !validAWSStoreEndpoint(field.value) {
			return fmt.Errorf("lore_storage.%s must be an HTTPS origin (loopback HTTP is allowed for local tests)", field.key)
		}
	}
	seen := make(map[string]bool, 4)
	for _, field := range []struct{ key, value string }{
		{"fragments_table", c.Fragments}, {"fragment_state_table", c.FragmentState},
		{"mutable_table", c.Mutable}, {"locks_table", c.Locks},
	} {
		if !tableName.MatchString(field.value) {
			return fmt.Errorf("lore_storage.%s must specify a DynamoDB table name", field.key)
		}
		if seen[field.value] {
			return errors.New("lore_storage DynamoDB table names must be distinct")
		}
		seen[field.value] = true
	}
	return nil
}

func validAWSStoreEndpoint(value string) bool {
	u, err := url.Parse(value)
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawPath != "" || u.ForceQuery || u.RawQuery != "" || u.Fragment != "" || strings.Contains(value, "#") {
		return false
	}
	ip := net.ParseIP(u.Hostname())
	return u.Scheme == "https" || (u.Scheme == "http" && ip != nil && ip.IsLoopback())
}

func renderAWSStore(b *strings.Builder, c AWSStoreConfig) {
	b.WriteString("[immutable_store]\nmode = \"aws\"\n\n[mutable_store]\nmode = \"aws\"\n\n[lock_store]\nmode = \"aws\"\n\n")
	b.WriteString("[plugins.aws.immutable_store]\n")
	stringValue := func(key, value string) {
		if value != "" {
			fmt.Fprintf(b, "%s = %s\n", key, tomlString(value))
		}
	}
	stringValue("s3_bucket", c.Bucket)
	stringValue("s3_region", c.S3Region)
	stringValue("s3_endpoint_url", c.S3Endpoint)
	fmt.Fprintf(b, "s3_force_path_style = %t\n", c.ForcePathStyle)
	stringValue("dynamodb_fragments_table", c.Fragments)
	stringValue("dynamodb_fragment_state_table", c.FragmentState)
	for _, store := range []struct{ name, table string }{{"immutable_store", ""}, {"mutable_store", c.Mutable}, {"lock_store", c.Locks}} {
		if store.table != "" {
			fmt.Fprintf(b, "[plugins.aws.%s]\n", store.name)
			stringValue("dynamodb_table", store.table)
		}
		stringValue("dynamodb_region", c.DynamoRegion)
		stringValue("dynamodb_endpoint_url", c.DynamoEndpoint)
		b.WriteString("\n")
	}
}

// Guard against accidentally changing where existing repositories live. A
// target marker is not a migration or a substitute for matching backups.
func checkManagedStoreTarget(cfg Config) error {
	marker := filepath.Join(cfg.DataRoot, ".aws-store-target")
	if info, err := os.Lstat(marker); err == nil {
		if cfg.AWSStore == nil {
			return errors.New("loreserver: this data directory uses AWS storage; restore its AWS configuration instead of starting with an empty local store")
		}
		if !info.Mode().IsRegular() || info.Size() != 65 {
			return errors.New("loreserver: invalid AWS storage target marker")
		}
		existing, err := os.ReadFile(marker)
		if err != nil {
			return fmt.Errorf("loreserver: read AWS storage target marker: %w", err)
		}
		if string(existing) != awsStoreTarget(*cfg.AWSStore) {
			return errors.New("loreserver: AWS storage target changed; restore the original target settings. Changing bucket, region, endpoint or table names does not migrate data")
		}
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("loreserver: inspect AWS storage target marker: %w", err)
	}
	if cfg.AWSStore == nil {
		return nil
	}
	for _, kind := range []string{"immutable", "mutable"} {
		if err := requireEmptyStore(filepath.Join(cfg.DataRoot, "stores", kind)); err != nil {
			return err
		}
	}
	// Persist the target before startup so later restarts cannot mistake
	// an initialised AWS target for an unused local directory.
	if err := os.MkdirAll(cfg.DataRoot, 0o750); err != nil {
		return err
	}
	file, err := os.OpenFile(marker, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("loreserver: reserve AWS storage target: %w", err)
	}
	_, writeErr := io.WriteString(file, awsStoreTarget(*cfg.AWSStore))
	if writeErr == nil {
		writeErr = file.Sync()
	}
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return fmt.Errorf("loreserver: persist AWS storage target: %w", err)
	}
	return nil
}

func requireEmptyStore(path string) error {
	dir, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("loreserver: inspect existing local storage: %w", err)
	}
	defer dir.Close()
	if _, err := dir.Readdirnames(1); errors.Is(err, io.EOF) {
		return nil
	} else if err != nil {
		return fmt.Errorf("loreserver: inspect existing local storage: %w", err)
	}
	return errors.New("loreserver: local store contains data; enabling AWS storage does not migrate existing Lore repositories")
}

func awsStoreTarget(c AWSStoreConfig) string {
	// Path style changes addressing, not the storage location.
	c.ForcePathStyle = false
	c.S3Endpoint = strings.TrimSuffix(c.S3Endpoint, "/")
	c.DynamoEndpoint = strings.TrimSuffix(c.DynamoEndpoint, "/")
	data, _ := json.Marshal(c)
	return fmt.Sprintf("%x\n", sha256.Sum256(data))
}
