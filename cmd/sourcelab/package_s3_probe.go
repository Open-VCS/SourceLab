package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/Open-VCS/SourceLab/internal/packageblob"
)

func cmdProbePackageS3(ctx context.Context, args []string, out io.Writer) error {
	if len(args) != 1 || args[0] != "--confirm-write" {
		return fmt.Errorf("%w: use probe-package-s3 --confirm-write to write disposable test objects", errUsage)
	}
	cfg, err := loadPersistentConfig()
	if err != nil {
		return fmt.Errorf("instance configuration: %w", err)
	}
	if !cfg.packageS3.Enabled() || cfg.packageS3.Endpoint == "" {
		return errors.New("package S3 probe requires explicitly configured HTTPS storage; no request was sent")
	}
	client, err := packageblob.NewS3(cfg.packageS3)
	if err != nil {
		return err
	}
	probe, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	if err := client.ProbeCapabilities(probe); err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, "Package S3 capability check passed: checksummed write, create-only enforcement, byte verification and cleanup.")
	return err
}
