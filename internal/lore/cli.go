// Package lore is SourceLab's process boundary to the upstream Lore CLI.
package lore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"time"
)

type CLI struct{ binary string }

// BinaryPath returns the resolved absolute path to the official CLI.
func (c CLI) BinaryPath() string { return c.binary }

// trustedCA is passed to CLI subprocesses as SSL_CERT_FILE so they can verify
// SourceLab's generated Lore transport CA. It is scoped to the child process
// instead of the SourceLab environment, which must keep its normal system roots
// for outbound HTTPS.
var trustedCA atomic.Value

// TrustCA makes subsequent CLI subprocesses trust the given PEM bundle.
func TrustCA(path string) {
	trustedCA.Store(path)
}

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

// defaultOutputLimit bounds captured stdout for ordinary commands.
const defaultOutputLimit = 1 << 20

// ErrOutputLimit reports that a command produced more output than the caller
// allowed. Callers that render large diffs use RunLimited to raise the bound.
var ErrOutputLimit = errors.New("Lore CLI output exceeded limit")

// Run executes a CLI command assembled by the backend, not raw user input.
func (c CLI) Run(ctx context.Context, dir string, offline bool, args ...string) (string, error) {
	return c.RunLimited(ctx, dir, offline, defaultOutputLimit, args...)
}

// RunLimited executes a CLI command with an explicit stdout cap.
func (c CLI) RunLimited(ctx context.Context, dir string, offline bool, limit int, args ...string) (string, error) {
	return c.runLimited(ctx, dir, offline, limit, nil, args...)
}

// RunWithAccessToken supplies a native credential via the child environment,
// never via argv. Clear other inherited credentials for this explicit call.
func (c CLI) RunWithAccessToken(ctx context.Context, dir, token string, args ...string) (string, error) {
	return c.runLimited(ctx, dir, false, defaultOutputLimit, &token, args...)
}

func (c CLI) runLimited(ctx context.Context, dir string, offline bool, limit int, token *string, args ...string) (string, error) {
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
	if ca, ok := trustedCA.Load().(string); ok && ca != "" {
		// rustls-native-certs and Go both honour SSL_CERT_FILE. Scoping it to
		// the CLI process avoids replacing SourceLab's own root store.
		cmd.Env = append(os.Environ(), "SSL_CERT_FILE="+ca)
	}
	if token != nil {
		env := cmd.Env
		if env == nil {
			env = os.Environ()
		}
		cmd.Env = make([]string, 0, len(env)+1)
		for _, entry := range env {
			name, _, _ := strings.Cut(entry, "=")
			switch name {
			case "LORE_ACCESS_TOKEN", "LORE_TOKEN", "LORE_IDENTITY_TOKEN":
				continue
			}
			cmd.Env = append(cmd.Env, entry)
		}
		cmd.Env = append(cmd.Env, "LORE_ACCESS_TOKEN="+*token)
	}

	if limit <= 0 {
		limit = defaultOutputLimit
	}
	out := &limitedOutput{limit: limit}
	cmd.Stdout = out
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("Lore CLI: %w", err)
	}
	return strings.TrimSpace(out.String()), nil
}

type limitedOutput struct {
	bytes.Buffer
	limit int
}

func (b *limitedOutput) Write(p []byte) (int, error) {
	if len(p)+b.Len() > b.limit {
		return 0, ErrOutputLimit
	}
	return b.Buffer.Write(p)
}
