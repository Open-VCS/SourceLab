package repoapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/mirrorbridge"
)

const repositoryTemplateMaxBytes = 8 << 20
const repositoryTemplateMaxPaths = 256

func repositoryTemplateManifest(walk func(func(string, json.RawMessage) error) error, nativeID, revision string, policy instanceconfig.SnapshotDownloadPolicy) (branchSnapshot, error) {
	policy.MaxBytes = min(policy.MaxBytes, repositoryTemplateMaxBytes)
	policy.MaxPaths = min(policy.MaxPaths, repositoryTemplateMaxPaths)
	ended, complete := false, false
	directories := make(map[string]bool)
	parents := make(map[string]bool)
	snapshot, err := branchSnapshotManifest(func(consume func(string, json.RawMessage) error) error {
		return walk(func(tag string, data json.RawMessage) error {
			// Consume first so even metadata bookkeeping uses the same
			// path, normalization, duplication, and size limits as ZIP.
			if err := consume(tag, data); err != nil {
				return err
			}
			switch tag {
			case "repositoryDumpBegin":
				var pin struct{ Repository string }
				if json.Unmarshal(data, &pin) != nil || !strings.EqualFold(pin.Repository, nativeID) {
					return errBranchSnapshotTree
				}
			case "repositoryStateDumpNode":
				var node pinnedRootNode
				if json.Unmarshal(data, &node) != nil || node.Flags&^uint32(0x5) != 0 || node.Mode&1 != 0 {
					return errBranchSnapshotTree
				}
				if strings.HasSuffix(node.Name, "/") {
					directories[strings.TrimSuffix(node.Name, "/")] = true
				} else {
					if node.Size == nil || *node.Size < 0 {
						return errBranchSnapshotTree
					}
					for parent := filepath.Dir(node.Name); parent != "."; parent = filepath.Dir(parent) {
						parents[parent] = true
					}
				}
			case "repositoryDumpEnd":
				ended = true
			case "complete":
				if !ended || complete || !successfulCodeOwnerLoreEvent(data) {
					return errBranchSnapshotTree
				}
				complete = true
			}
			return nil
		})
	}, revision, policy)
	if err != nil {
		return branchSnapshot{}, err
	}
	if !complete || len(snapshot.files) == 0 {
		return branchSnapshot{}, errBranchSnapshotTree
	}
	for name := range directories {
		if !parents[name] {
			return branchSnapshot{}, errBranchSnapshotTree
		}
	}
	return snapshot, nil
}

func readRepositoryTemplateFiles(ctx context.Context, dir string, manifest branchSnapshot) ([]repositoryInitialFile, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	files := make([]repositoryInitialFile, 0, len(manifest.files))
	for _, entry := range manifest.files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		file, info, err := openSnapshotEntry(root, entry)
		if err != nil {
			return nil, err
		}
		if info.Mode().Perm()&0o111 != 0 {
			_ = file.Close()
			return nil, errBranchSnapshotTree
		}
		data, err := io.ReadAll(io.LimitReader(snapshotReader{ctx, file}, entry.size+1))
		_ = file.Close()
		if err != nil {
			return nil, err
		}
		if int64(len(data)) != entry.size {
			return nil, errBranchSnapshotTree
		}
		files = append(files, repositoryInitialFile{entry.name, data})
	}
	return files, nil
}

// loadRepositoryTemplatePin stages only the already-authorized source.
// The caller must still fence exact consent at destination publication.
func (s *Server) loadRepositoryTemplatePin(ctx context.Context, repo *repository, actor, branch, revision string) ([]repositoryInitialFile, error) {
	if s.remote == "" || repo.LoreRepositoryID == nil || !fullMergeHash(branch, 32) || !fullMergeHash(revision, 64) {
		return nil, errBranchSnapshotTree
	}
	cli, ok := s.lore.(branchSnapshotLore)
	if !ok {
		return nil, errBranchSnapshotTree
	}
	select {
	case branchSnapshotSlots <- struct{}{}:
		defer func() { <-branchSnapshotSlots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
		return nil, fmt.Errorf("native snapshot preparation is busy")
	}
	policy := s.configuration.SnapshotDownloads()
	ctx, cancel := context.WithTimeout(ctx, min(policy.PreparationTimeout, 2*time.Minute))
	defer cancel()
	workspace, err := s.repositoryWorkspace(ctx, repo)
	if err != nil {
		return nil, err
	}
	token, err := s.accessToken(ctx, actor)
	if err != nil {
		return nil, err
	}
	scratch := s.mirrorWorkspace
	if scratch == "" {
		scratch = s.root
	}
	staging, err := os.MkdirTemp(scratch, ".repository-template-")
	if err != nil {
		return nil, err
	}
	var release func()
	defer func() {
		_ = os.RemoveAll(staging)
		if release != nil {
			release()
		}
	}()
	pin := branch + "@" + revision
	manifest, err := repositoryTemplateManifest(func(visit func(string, json.RawMessage) error) error {
		return mirrorbridge.WalkRemoteLoreDump(ctx, cli.BinaryPath(), workspace, pin, cli.MirrorReadEnvironment(staging, token), visit)
	}, *repo.LoreRepositoryID, revision, policy)
	if err != nil {
		return nil, err
	}
	guarded, releaseDisk, err := reserveSnapshotDisk(ctx, staging, manifest.diskBudget(0))
	if err != nil {
		return nil, err
	}
	release, ctx = releaseDisk, guarded
	token, err = s.accessToken(ctx, actor)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(staging, "clone")
	if err := cli.RunMirrorTransfer(ctx, staging, token, "--no-block", "clone", "--revision", pin,
		"--max-size", fmt.Sprint(2*repositoryTemplateMaxBytes), s.remoteURL(repo), dir); err != nil {
		return nil, err
	}
	if !mergeCloneMatches(dir, repo) {
		return nil, errBranchSnapshotTree
	}
	events, err := s.mergeLore(ctx, dir, "", true, "branch", "list")
	if err != nil || !hasMergeBranch(events, branch, revision) {
		return nil, errBranchSnapshotTree
	}
	return readRepositoryTemplateFiles(ctx, dir, manifest)
}
