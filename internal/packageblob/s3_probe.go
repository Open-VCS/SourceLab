package packageblob

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"
	"github.com/google/uuid"
)

type probeObject struct{ key, version string }

// ProbeCapabilities is an opt-in operator check. It never writes a package
// key, queries package metadata or modifies bucket configuration.
func (s *S3Store) ProbeCapabilities(ctx context.Context) (result error) {
	if err := s.Check(ctx); err != nil {
		return fmt.Errorf("cannot list the configured package object prefix: %w", err)
	}
	probeID := uuid.NewString()
	prefix := s.prefix + "_probe/" + probeID + "/"
	var attempted []probeObject
	defer func() { result = errors.Join(result, s.cleanupProbe(ctx, probeID, attempted)) }()
	put := func(key string, body []byte, checksum [32]byte) error {
		digest := sha256.Sum256(body)
		output, err := s.putImmutable(ctx, key, bytes.NewReader(body), int64(len(body)), hex.EncodeToString(digest[:]), checksum[:])
		item := probeObject{key: key}
		if output != nil {
			item.version = aws.ToString(output.VersionId)
		}
		if err == nil || !s3ErrorCode(err, "PreconditionFailed", "BadDigest", "ChecksumMismatch") {
			attempted = append(attempted, item)
		}
		return err
	}
	key := prefix + "create-only"
	first := []byte("SourceLab package storage probe\n")
	second := []byte("SourceLab duplicate probe\n")
	if err := put(key, first, sha256.Sum256(first)); err != nil {
		return fmt.Errorf("provider did not accept the required checksummed create-only write: %w", s3PublicError(err))
	}
	if err := s.probeRead(ctx, key, first); err != nil {
		return err
	}
	if !s3ErrorCode(put(key, second, sha256.Sum256(second)), "PreconditionFailed") {
		return errors.New("provider did not enforce the package create-only condition")
	}
	if err := s.probeRead(ctx, key, first); err != nil {
		return err
	}
	key = prefix + "bad-checksum"
	if !s3ErrorCode(put(key, first, sha256.Sum256(second)), "BadDigest", "ChecksumMismatch") {
		return errors.New("provider did not explicitly reject an incorrect SHA-256 checksum")
	}
	if err := s.probeAbsent(ctx, key); err != nil {
		attempted = append(attempted, probeObject{key: key})
		return errors.New("provider did not confirm the rejected write left no object")
	}
	return nil
}

func (s *S3Store) cleanupProbe(ctx context.Context, id string, attempted []probeObject) error {
	if len(attempted) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	var failed bool
	keys := map[string]bool{}
	for _, item := range attempted {
		args := &s3.DeleteObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(item.key)}
		if item.version != "" {
			args.VersionId = aws.String(item.version)
		}
		if _, err := s.client.DeleteObject(ctx, args); err != nil {
			failed = true
		}
		keys[item.key] = true
	}
	for key := range keys {
		if err := s.probeAbsent(ctx, key); err != nil {
			failed = true
		}
	}
	if failed {
		return fmt.Errorf("package S3 probe could not confirm cleanup for isolated probe %s", id)
	}
	return nil
}

func s3ErrorCode(err error, codes ...string) bool {
	var api smithy.APIError
	if !errors.As(err, &api) {
		return false
	}
	for _, code := range codes {
		if api.ErrorCode() == code {
			return true
		}
	}
	return false
}

func (s *S3Store) probeAbsent(ctx context.Context, key string) error {
	_, err := s.client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)})
	if errors.Is(s3PublicError(err), os.ErrNotExist) {
		return nil
	}
	return errors.New("expected probe object to be absent")
}

func (s *S3Store) probeRead(ctx context.Context, key string, expected []byte) error {
	hash := sha256.Sum256(expected)
	digest := hex.EncodeToString(hash[:])
	head, err := s.client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)})
	if err != nil || aws.ToInt64(head.ContentLength) != int64(len(expected)) || head.Metadata["sourcelab-sha256"] != digest {
		return errors.New("provider did not serve matching probe size and SHA-256 metadata")
	}
	obj, err := s.client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)})
	if err != nil {
		return errors.New("could not read back the package S3 probe object")
	}
	defer obj.Body.Close()
	actual, err := io.ReadAll(io.LimitReader(obj.Body, int64(len(expected))+1))
	if err != nil || !bytes.Equal(actual, expected) || obj.Metadata["sourcelab-sha256"] != digest {
		return errors.New("provider did not return the original package S3 probe bytes")
	}
	return nil
}
