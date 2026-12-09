// Package testfixture contains helpers used only by disposable integrations.
package testfixture

import (
	"net"
	"net/url"
	"os"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/packageblob"
	"github.com/google/uuid"
)

// S3 returns a unique prefix in a pre-provisioned test bucket. Never dial
// a real provider even if a test environment variable is set accidentally.
func S3(t testing.TB, bucket string) packageblob.S3Config {
	t.Helper()
	endpoint := os.Getenv("SOURCELAB_TEST_S3_ENDPOINT")
	if endpoint == "" {
		t.Skip("set SOURCELAB_TEST_S3_ENDPOINT to the disposable local HTTPS S3 server")
	}
	u, err := url.Parse(endpoint)
	if err != nil || !net.ParseIP(u.Hostname()).IsLoopback() {
		t.Fatal("S3 integration requires a literal loopback IP endpoint")
	}
	cfg := packageblob.S3Config{
		Endpoint: endpoint, Region: "us-east-1", Bucket: bucket, Prefix: "sourcelab-tests/" + uuid.NewString(),
		PathStyle: true, AccessKey: "sourcelab-fixture-access", SecretKey: "sourcelab-fixture-secret-for-local-testing",
	}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	return cfg
}
