package ociregistry_test

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/testfixture"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// registryStorage optionally runs the same authorization and restart checks
// against real, TLS-verified S3-compatible storage. The restore callback
// requires that the registry be stopped before it copies its object prefix.
func registryStorage(t *testing.T, work string) (string, []string, func() string) {
	t.Helper()
	if os.Getenv("SOURCELAB_TEST_OCI_S3") != "1" {
		return fmt.Sprintf("  filesystem:\n    rootdirectory: %q", filepath.Join(work, "storage")), nil, nil
	}
	config := testfixture.S3(t, "sourcelab-registry")
	configuration := func(prefix string) string {
		return fmt.Sprintf(`  s3:
    bucket: %q
    region: %q
    regionendpoint: %q
    rootdirectory: %q
    forcepathstyle: true
    secure: true
    skipverify: false
  redirect:
    disable: true`, config.Bucket, config.Region, config.Endpoint, prefix)
	}
	env := []string{
		"AWS_ACCESS_KEY_ID=" + config.AccessKey, "AWS_SECRET_ACCESS_KEY=" + config.SecretKey,
		"AWS_EC2_METADATA_DISABLED=true", "SSL_CERT_FILE=" + os.Getenv("SSL_CERT_FILE"),
	}
	return configuration(config.Prefix), env, func() string {
		t.Helper()
		client := s3.New(s3.Options{
			Region: config.Region, BaseEndpoint: aws.String(config.Endpoint), UsePathStyle: true,
			Credentials: credentials.NewStaticCredentialsProvider(config.AccessKey, config.SecretKey, ""),
		})
		source, target := config.Prefix+"/", config.Prefix+"-restored/"
		pages := s3.NewListObjectsV2Paginator(client, &s3.ListObjectsV2Input{
			Bucket: aws.String(config.Bucket), Prefix: aws.String(source),
		})
		copied := 0
		for pages.HasMorePages() {
			page, err := pages.NextPage(t.Context())
			if err != nil {
				t.Fatalf("list registry copy source: %v", err)
			}
			for _, object := range page.Contents {
				key := aws.ToString(object.Key)
				suffix, ok := strings.CutPrefix(key, source)
				if !ok || suffix == "" {
					t.Fatalf("unexpected object outside the disposable prefix: %q", key)
				}
				_, err := client.CopyObject(t.Context(), &s3.CopyObjectInput{
					Bucket: aws.String(config.Bucket), Key: aws.String(target + suffix),
					CopySource: aws.String((&url.URL{Path: config.Bucket + "/" + key}).EscapedPath()),
				})
				if err != nil {
					t.Fatalf("copy registry object to its recovery prefix: %v", err)
				}
				copied++
			}
		}
		if copied == 0 {
			t.Fatal("registry did not persist data in the intended S3 prefix")
		}
		t.Logf("restored %d registry objects to a fresh S3 prefix", copied)
		return configuration(strings.TrimSuffix(target, "/"))
	}
}
