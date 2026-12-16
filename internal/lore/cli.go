// Package lore is SourceLab's process boundary to the upstream Lore CLI.
package lore

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/Open-VCS/SourceLab/internal/processlease"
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
	return c.runLimited(ctx, dir, offline, limit, nil, false, args...)
}

// RunWithAccessToken supplies a native credential via the child environment,
// never via argv. Clear other inherited credentials for this explicit call.
func (c CLI) RunWithAccessToken(ctx context.Context, dir, token string, args ...string) (string, error) {
	return c.RunLimitedWithAccessToken(ctx, dir, token, defaultOutputLimit, args...)
}

// RunLimitedWithAccessToken is the capped variant for repository metadata
// reads that need a larger, explicitly bounded output budget.
func (c CLI) RunLimitedWithAccessToken(ctx context.Context, dir, token string, limit int, args ...string) (string, error) {
	return c.runLimited(ctx, dir, false, limit, &token, false, args...)
}

// RunMirrorTransfer runs a native clone/push under the cancellable job
// context. Transfer progress is discarded; the caller independently verifies
// the pinned checkout or published branch tip. Credentials never enter argv.
func (c CLI) RunMirrorTransfer(ctx context.Context, dir, token string, args ...string) error {
	_, err := c.runLimited(ctx, dir, false, 0, &token, true, args...)
	return err
}

// RunMirrorMerge keeps only merge evidence and never captures a directory's
// worth of progress messages. The HTTP caller owns cancellation.
func (c CLI) RunMirrorMerge(ctx context.Context, dir, token string, args ...string) (string, error) {
	return c.runMergeEvidence(ctx, dir, token, false, args...)
}

// RunMergePreflight reads Lore's three-way branch diff with text auto-resolve.
// Neither a dry-run merge on a bare clone (missing the working files for text
// auto-merge) nor an ordinary two-way file diff gives this result.
func (c CLI) RunMergePreflight(ctx context.Context, dir, token, source, target string) (string, error) {
	return c.runMergeEvidence(ctx, dir, token, true, "--remote", "--file-size-limit", "33554432",
		"branch", "diff", "--auto-resolve", "--source", source, target)
}

func (c CLI) runMergeEvidence(ctx context.Context, dir, token string, preflight bool, args ...string) (string, error) {
	if !filepath.IsAbs(dir) {
		return "", errors.New("mirror merge requires absolute scratch")
	}
	flags := []string{"--json", "--non-interactive", "--no-pager", "--no-block", "--no-gc", "--repository", dir}
	cmd := exec.CommandContext(ctx, c.binary, append(flags, args...)...)
	processlease.Attach(ctx, cmd)
	cmd.Dir, cmd.Env = dir, c.MirrorReadEnvironment(dir, token)
	out := &mirrorMergeSummary{preflight: preflight}
	cmd.Stdout = out
	if err := cmd.Run(); err != nil {
		return "", err
	}
	return out.result.String(), nil
}

type mirrorMergeSummary struct {
	pending, result bytes.Buffer
	preflight       bool
}

func (s *mirrorMergeSummary) Write(p []byte) (int, error) {
	n := len(p)
	for len(p) > 0 {
		line, tail, complete := bytes.Cut(p, []byte{'\n'})
		if s.pending.Len()+len(line) > defaultOutputLimit {
			return 0, ErrOutputLimit
		}
		_, _ = s.pending.Write(line)
		if !complete {
			break
		}
		var event struct {
			Tag string `json:"tagName"`
		}
		if json.Unmarshal(s.pending.Bytes(), &event) == nil {
			if event.Tag == "branchMergeStartBegin" || event.Tag == "branchMergeStartEnd" ||
				event.Tag == "revisionCommitRevision" || (s.preflight && (event.Tag == "branchDiffBegin" || event.Tag == "branchDiffConflictBegin" ||
				event.Tag == "branchDiffConflict" || event.Tag == "branchDiffConflictEnd" ||
				event.Tag == "branchDiffEnd" || event.Tag == "complete")) {
				if s.result.Len()+s.pending.Len()+1 > defaultOutputLimit {
					return 0, ErrOutputLimit
				}
				_, _ = s.result.Write(s.pending.Bytes())
				_ = s.result.WriteByte('\n')
			}
		}
		s.pending.Reset()
		p = tail
	}
	return n, nil
}

// MirrorReadEnvironment scopes native streaming reads to a job-owned
// home and the supervised Lore trust bundle. The caller supplies its checked
// local repository credential; process-wide token/proxy options are ignored.
func (c CLI) MirrorReadEnvironment(scratch, token string) []string {
	env := []string{
		"HOME=" + scratch, "XDG_CONFIG_HOME=" + filepath.Join(scratch, "config"),
		"XDG_DATA_HOME=" + filepath.Join(scratch, "data"), "TMPDIR=" + scratch,
		"LORE_FRAGMENT_BUDGET_MIB=64",
	}
	if ca, ok := trustedCA.Load().(string); ok && ca != "" {
		env = append(env, "SSL_CERT_FILE="+ca)
	}
	if token != "" {
		env = append(env, "LORE_ACCESS_TOKEN="+token)
	}
	return env
}

func (c CLI) runLimited(ctx context.Context, dir string, offline bool, limit int, token *string, transfer bool, args ...string) (string, error) {
	if !transfer {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
	}
	if dir != "" {
		if !filepath.IsAbs(dir) {
			return "", fmt.Errorf("repository directory must be absolute")
		}
		flags := []string{"--no-pager", "--non-interactive", "--repository", dir}
		if offline {
			flags = append(flags, "--offline")
		}
		if transfer {
			flags = append(flags, "--no-gc")
		}
		args = append(flags, args...)
	}
	cmd := exec.CommandContext(ctx, c.binary, args...)
	processlease.Attach(ctx, cmd)
	cmd.Dir = dir
	if ca, ok := trustedCA.Load().(string); ok && ca != "" {
		// rustls-native-certs and Go both honour SSL_CERT_FILE. Scoping it to
		// the CLI process avoids replacing SourceLab's own root store.
		cmd.Env = append(os.Environ(), "SSL_CERT_FILE="+ca)
	}
	if transfer && token != nil {
		cmd.Env = c.MirrorReadEnvironment(dir, *token)
	} else if token != nil {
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
	var stderr loreFailureOutput
	if !transfer {
		cmd.Stdout, cmd.Stderr = out, &stderr
	}
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if kind := loreFailureKind(out.Bytes(), stderr.Bytes()); kind != "" {
			return "", fmt.Errorf("Lore CLI (%s): %w", kind, err)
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
