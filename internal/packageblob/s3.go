package packageblob

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"
	"github.com/google/uuid"
)

// S3Config is deployment configuration. Credentials are not reported or
// copied into backups. The prefix must be reserved for a single installation.
type S3Config struct {
	Bucket, Region, Endpoint, Prefix   string
	AccessKey, SecretKey, SessionToken string
	PathStyle                          bool
}

func (cfg S3Config) Enabled() bool { return cfg.Bucket != "" }

var s3Bucket = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,61}[a-z0-9]$`)
var s3Region = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
var s3Segment = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// Validate rejects unportable addressing syntax and credential-bearing URLs.
// The endpoint is an operator setting, never a repository-controlled value.
func (cfg S3Config) Validate() error {
	if !cfg.Enabled() {
		return nil
	}
	if !s3Bucket.MatchString(cfg.Bucket) || !s3Region.MatchString(cfg.Region) ||
		len(cfg.Prefix) > 256 || cfg.AccessKey == "" || cfg.SecretKey == "" {
		return errors.New("S3 package storage requires a valid bucket, region, private prefix and both credentials")
	}
	for _, part := range strings.Split(cfg.Prefix, "/") {
		if !s3Segment.MatchString(part) {
			return errors.New("S3 package prefix must contain safe nonempty path segments without a trailing slash")
		}
	}
	if cfg.Endpoint != "" {
		u, err := url.Parse(cfg.Endpoint)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Opaque != "" ||
			u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawPath != "" ||
			(u.Path != "" && u.Path != "/") || strings.Contains(cfg.Endpoint, "#") {
			return errors.New("S3 package endpoint must be an HTTPS origin without credentials, paths, queries or fragments")
		}
	}
	return nil
}

// VerifiedFile is a private seekable descriptor containing verified object
// bytes. Close also drops the S3 download spool when used with object storage.
type VerifiedFile interface {
	io.ReadSeekCloser
	Stat() (os.FileInfo, error)
}

// S3Store stores immutable package payloads in the configured bucket. A
// private local Store supplies the spool and the service/backup/GC lock.
type S3Store struct {
	client                *s3.Client
	bucket, prefix, scope string
}

func NewS3(cfg S3Config) (*S3Store, error) {
	return newS3(cfg, &http.Client{
		// A redirect could change the address covered by an operator's trust
		// decision. Never forward bucket credentials to a different origin.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			TLSHandshakeTimeout:    10 * time.Second,
			ResponseHeaderTimeout:  30 * time.Second,
			IdleConnTimeout:        90 * time.Second,
			MaxResponseHeaderBytes: 64 << 10,
		},
	})
}

func newS3(cfg S3Config, client aws.HTTPClient) (*S3Store, error) {
	if !cfg.Enabled() {
		return nil, nil
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	opts := s3.Options{
		Region:       cfg.Region,
		Credentials:  credentials.NewStaticCredentialsProvider(cfg.AccessKey, cfg.SecretKey, cfg.SessionToken),
		HTTPClient:   client,
		UsePathStyle: cfg.PathStyle,
		// PutObject supplies a SHA-256 checksum explicitly. Do not introduce
		// optional SDK checksum/trailer behavior for other requests.
		RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
		ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired,
	}
	if cfg.Endpoint != "" {
		opts.BaseEndpoint = aws.String(strings.TrimSuffix(cfg.Endpoint, "/"))
	}
	// Bind cleanup receipts to the storage target, not to one access key.
	scope := sha256.Sum256([]byte(strings.TrimSuffix(cfg.Endpoint, "/") + "\x00" + cfg.Region + "\x00" + cfg.Bucket + "\x00" + cfg.Prefix))
	return &S3Store{client: s3.New(opts), bucket: cfg.Bucket, prefix: cfg.Prefix + "/", scope: hex.EncodeToString(scope[:])}, nil
}

func (s *S3Store) key(id string) (string, error) {
	parsed, err := uuid.Parse(id)
	if err != nil || parsed == uuid.Nil || parsed.String() != id {
		return "", ErrCorrupt
	}
	return s.prefix + id, nil
}

func (s *S3Store) Check(ctx context.Context) error {
	// Check only the configured prefix. This needs no account-wide listing or
	// bucket creation grant and is compatible with prefix-scoped credentials.
	_, err := s.client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
		Bucket: aws.String(s.bucket), Prefix: aws.String(s.prefix), MaxKeys: aws.Int32(1),
	})
	return s3PublicError(err)
}

func s3PublicError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return context.DeadlineExceeded
	}
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	var api smithy.APIError
	if errors.As(err, &api) {
		switch api.ErrorCode() {
		case "PreconditionFailed":
			return ErrExists
		case "NotFound", "NoSuchKey", "404":
			return os.ErrNotExist
		}
	}
	// Do not return provider error bodies, signed URLs, access keys or hosts
	// to HTTP responses, scheduled backup output, or process logs.
	return errors.New("S3 package storage operation failed")
}

func validS3Digest(size int64, digest string) ([]byte, error) {
	if size < 1 || size > 1<<30 || len(digest) != sha256.Size*2 {
		return nil, ErrCorrupt
	}
	bytes, err := hex.DecodeString(digest)
	if err != nil || hex.EncodeToString(bytes) != digest {
		return nil, ErrCorrupt
	}
	return bytes, nil
}

func (s *S3Store) CheckObject(ctx context.Context, id string, size int64, digest string) error {
	key, err := s.key(id)
	if err != nil {
		return err
	}
	if _, err := validS3Digest(size, digest); err != nil {
		return err
	}
	out, err := s.client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)})
	if err != nil {
		return s3PublicError(err)
	}
	if aws.ToInt64(out.ContentLength) != size || out.Metadata["sourcelab-sha256"] != digest {
		return ErrCorrupt
	}
	return nil
}

// Publish uses a create-only conditional request. A response can be lost
// after remote publication; the caller must not remove the object on error.
// A later bounded, fenced cleanup reconciles it against committed metadata.
func (s *S3Store) Publish(ctx context.Context, staged *Staged, id string) error {
	key, err := s.key(id)
	if err != nil {
		return err
	}
	if staged == nil {
		return ErrCorrupt
	}
	digest, err := validS3Digest(staged.Size, staged.SHA256)
	if err != nil {
		return err
	}
	if err := staged.withReader(func(body io.ReadSeeker) error {
		_, err := s.putImmutable(ctx, key, body, staged.Size, staged.SHA256, digest)
		return s3PublicError(err)
	}); err != nil {
		return err
	}
	// Never publish SQL metadata for an acknowledged write if the
	// provider cannot immediately serve the expected object metadata.
	return s.CheckObject(ctx, id, staged.Size, staged.SHA256)
}

// putImmutable keeps the operator probe's wire behavior identical to package publication.
func (s *S3Store) putImmutable(ctx context.Context, key string, body io.Reader, size int64, digest string, checksum []byte) (*s3.PutObjectOutput, error) {
	return s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(s.bucket), Key: aws.String(key),
		Body: body, ContentLength: aws.Int64(size), ContentType: aws.String("application/octet-stream"),
		IfNoneMatch: aws.String("*"), ChecksumSHA256: aws.String(base64.StdEncoding.EncodeToString(checksum)),
		Metadata: map[string]string{"sourcelab-sha256": digest},
	})
}

// OpenVerified downloads to the bounded private stage, compares the digest
// with SQL metadata, then returns an already verified seekable descriptor.
// Never hand out an unverified upstream range or a bucket URL.
func (s *S3Store) OpenVerified(ctx context.Context, spool *Store, id string, size int64, digest string) (VerifiedFile, error) {
	key, err := s.key(id)
	if err != nil || spool == nil {
		return nil, ErrCorrupt
	}
	if _, err := validS3Digest(size, digest); err != nil {
		return nil, err
	}
	out, err := s.client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)})
	if err != nil {
		return nil, s3PublicError(err)
	}
	defer out.Body.Close()
	if aws.ToInt64(out.ContentLength) != size || out.Metadata["sourcelab-sha256"] != digest {
		return nil, ErrCorrupt
	}
	staged, err := spool.Stage(ctx, out.Body, size)
	if err != nil {
		return nil, errors.New("could not stage the S3 package file")
	}
	if staged.Size != size || staged.SHA256 != digest {
		_ = staged.Close()
		return nil, ErrCorrupt
	}
	f, err := staged.verifiedReader()
	if err != nil {
		_ = staged.Close()
	}
	return f, err
}

// Scope identifies this bucket/prefix for cleanup authorization without
// recording the storage address or credentials in a receipt.
func (s *S3Store) Scope() string { return s.scope }

// Delete removes only a caller-authorized immutable object. Never enumerate
// a prefix and infer ownership from an object's UUID or missing SQL row.
func (s *S3Store) Delete(ctx context.Context, id string) error {
	key, err := s.key(id)
	if err != nil {
		return err
	}
	_, err = s.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)})
	return s3PublicError(err)
}

// PublishBytes publishes a bounded in-memory payload under a tracked object ID.
// It shares the package transport, checksum headers and immutable-write policy.
func (s *S3Store) PublishBytes(ctx context.Context, id string, body []byte) error {
	key, err := s.key(id)
	if err != nil {
		return err
	}
	checksum := sha256.Sum256(body)
	digest := hex.EncodeToString(checksum[:])
	size := int64(len(body))
	if _, err := validS3Digest(size, digest); err != nil {
		return err
	}
	if _, err := s.putImmutable(ctx, key, bytes.NewReader(body), size, digest, checksum[:]); err != nil {
		return s3PublicError(err)
	}
	return s.CheckObject(ctx, id, size, digest)
}

// ReadVerifiedBytes verifies metadata and complete bytes before making the
// payload visible. Callers supply their own bounded limit before any S3 I/O.
func (s *S3Store) ReadVerifiedBytes(ctx context.Context, id string, size, limit int64, digest string) ([]byte, error) {
	key, err := s.key(id)
	if err != nil || size > limit {
		return nil, ErrCorrupt
	}
	if _, err := validS3Digest(size, digest); err != nil {
		return nil, err
	}
	out, err := s.client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)})
	if err != nil {
		return nil, s3PublicError(err)
	}
	defer out.Body.Close()
	if aws.ToInt64(out.ContentLength) != size || out.Metadata["sourcelab-sha256"] != digest {
		return nil, ErrCorrupt
	}
	raw, err := io.ReadAll(io.LimitReader(out.Body, size+1))
	if err != nil || int64(len(raw)) != size {
		return nil, ErrCorrupt
	}
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != digest {
		return nil, ErrCorrupt
	}
	return raw, nil
}
