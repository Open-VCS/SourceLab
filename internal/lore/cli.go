// Package lore is SourceLab's process boundary to the upstream Lore CLI.
package lore

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type CLI struct{ binary string }

func Open(binary string) (CLI, error) {
	if binary == "" {
		binary = "lore"
	}
	path, err := exec.LookPath(binary)
	if err != nil {
		return CLI{}, err
	}
	path, err = filepath.Abs(path)
	return CLI{binary: path}, err
}

func (c CLI) Version(ctx context.Context) (string, error) {
	return c.run(ctx, "", "--version")
}

// Create initializes a local repository in a caller-owned directory.
func (c CLI) Create(ctx context.Context, dir, name string) (string, error) {
	if _, err := c.run(ctx, dir, "repository", "create", "--", name); err != nil {
		return "", err
	}
	return c.ID(ctx, dir)
}

var repositoryID = regexp.MustCompile(`(?m)^Repository ([0-9a-f]{32})\r?$`)

func (c CLI) ID(ctx context.Context, dir string) (string, error) {
	out, err := c.run(ctx, dir, "status")
	if err != nil {
		return "", err
	}
	id := repositoryID.FindStringSubmatch(out)
	if id == nil {
		return "", fmt.Errorf("Lore status did not return a repository ID")
	}
	return id[1], nil
}

func (c CLI) History(ctx context.Context, dir string, limit int) (string, error) {
	if limit < 1 || limit > 100 {
		return "", fmt.Errorf("history limit must be between 1 and 100")
	}
	return c.run(ctx, dir, "history", "--oneline", fmt.Sprint(limit))
}

func (c CLI) run(ctx context.Context, dir string, args ...string) (string, error) {
	return c.Run(ctx, dir, true, args...)
}

// Run executes a CLI command assembled by the backend, not raw user input.
func (c CLI) Run(ctx context.Context, dir string, offline bool, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if dir != "" {
		if !filepath.IsAbs(dir) {
			return "", fmt.Errorf("repository directory must be absolute")
		}
		flags := []string{"--no-pager", "--non-interactive", "--repository", dir}
		if offline {
			flags = append(flags, "--offline")
		}
		args = append(flags, args...)
	}
	cmd := exec.CommandContext(ctx, c.binary, args...)
	cmd.Dir = dir
	out := &limitedOutput{}
	cmd.Stdout = out
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("Lore CLI: %w", err)
	}
	return strings.TrimSpace(out.String()), nil
}

type limitedOutput struct{ bytes.Buffer }

func (b *limitedOutput) Write(p []byte) (int, error) {
	if len(p)+b.Len() > 1<<20 {
		return 0, fmt.Errorf("Lore CLI output exceeded 1 MiB")
	}
	return b.Buffer.Write(p)
}
