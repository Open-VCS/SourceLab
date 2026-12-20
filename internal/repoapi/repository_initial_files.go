package repoapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
)

const initialRepositoryCommit = "Initialize repository"

var emptyLoreRevision = strings.Repeat("0", 64)

// Text templates from SPDX License List Data v3.26.0 (CC0).
//
//go:embed license_templates/*.txt
var initialLicenseTemplates embed.FS

type repositoryInitialFile struct {
	name string
	data []byte
}

func supportedInitialLicense(id string) bool {
	switch id {
	case "", "MIT", "Apache-2.0", "GPL-3.0-only":
		return true
	default:
		return false
	}
}

func makeRepositoryInitialFiles(readme bool, license string, repo repository, holder string) ([]repositoryInitialFile, error) {
	var files []repositoryInitialFile
	if readme {
		text := "# " + repo.Slug + "\n"
		if repo.Description != "" {
			text += "\n" + repo.Description + "\n"
		}
		files = append(files, repositoryInitialFile{"README.md", []byte(text)})
	}
	if license != "" {
		text, err := initialLicenseTemplates.ReadFile("license_templates/" + license + ".txt")
		if err != nil {
			return nil, err
		}
		if license == "MIT" {
			if holder == "" || len(repo.CreatedAt) < 4 {
				return nil, errors.New("missing license copyright notice details")
			}
			text = bytes.ReplaceAll(text, []byte("<year> <copyright holders>"), []byte(repo.CreatedAt[:4]+" "+holder))
		}
		files = append(files, repositoryInitialFile{"LICENSE", text})
	}
	return files, nil
}

func fingerprintInitialFiles(files []repositoryInitialFile) *string {
	if len(files) == 0 {
		return nil
	}
	digest := sha256.New()
	for _, file := range files {
		_, _ = fmt.Fprintf(digest, "%s\x00%d\x00", file.name, len(file.data))
		_, _ = digest.Write(file.data)
	}
	result := hex.EncodeToString(digest.Sum(nil))
	return &result
}

func sameInitialFingerprint(a, b *string) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

type repositoryInitializationTokenProvider interface {
	LoreRepositoryInitializationToken(context.Context, string, string, string) (string, func(), error)
}

func (s *Server) commitRepositoryInitialFiles(ctx context.Context, workspace string, receipt repositoryCreation, loreID string, files []repositoryInitialFile) error {
	unavailable := func(message string) error {
		return &apiError{status: http.StatusBadGateway, message: message}
	}
	var token string
	if s.remote != "" && s.tokens != nil {
		provider, ok := s.tokens.(repositoryInitializationTokenProvider)
		if !ok {
			return unavailable("native repository initialization credential is unavailable")
		}
		var revoke func()
		var err error
		token, revoke, err = provider.LoreRepositoryInitializationToken(ctx, receipt.OwnerID, receipt.LeaseID, loreID)
		if err != nil || token == "" || revoke == nil {
			return unavailable("native repository initialization credential is unavailable")
		}
		defer revoke()
	}
	// Imported or externally changed workspaces must never be overwritten.
	status, err := s.runLore(ctx, workspace, true, "status")
	if err != nil {
		return unavailable("could not inspect the initial Lore workspace")
	}
	var current struct {
		Repository, Branch, RevisionLocal string
		RevisionLocalNumber               uint64
	}
	for _, event := range status {
		if event.TagName == "repositoryStatusRevision" && json.Unmarshal(event.Data, &current) == nil {
			break
		}
	}
	if current.Repository != loreID || !fullMergeHash(current.Branch, 32) {
		return unavailable("could not verify the initial Lore branch")
	}

	remoteTip := func() (string, error) {
		events, err := s.mergeLore(ctx, workspace, token, false, "--remote", "branch", "info", current.Branch)
		if err != nil {
			return "", err
		}
		for _, event := range events {
			var row struct {
				ID, LatestRemote string
				Archived         bool
			}
			if event.TagName == "branchInfo" && json.Unmarshal(event.Data, &row) == nil &&
				row.ID == current.Branch && !row.Archived && (row.LatestRemote == emptyLoreRevision || fullMergeHash(row.LatestRemote, 64)) {
				return row.LatestRemote, nil
			}
		}
		return "", errors.New("initial branch is not available")
	}
	remoteBefore := emptyLoreRevision
	if s.remote != "" {
		info, err := s.mergeLore(ctx, workspace, token, false, "repository", "info", "--remote")
		if err != nil || readDefaultBranch(info) != current.Branch {
			return unavailable("could not verify the default Lore branch")
		}
		remoteBefore, err = remoteTip()
		if err != nil {
			return unavailable("could not verify the remote initial Lore branch")
		}
	}
	revision := current.RevisionLocal
	if receipt.InitialRevision != nil && (revision != *receipt.InitialRevision || current.RevisionLocalNumber != 1) {
		return unavailable("initial Lore workspace differs from its recorded revision")
	}
	if receipt.InitialRevision == nil {
		switch {
		case current.RevisionLocalNumber == 0 && revision == emptyLoreRevision && remoteBefore == emptyLoreRevision:
			if err := writeRepositoryInitialFiles(workspace, files); err != nil {
				return unavailable("could not write initial repository files without overwriting existing files")
			}
			paths := make([]string, 0, len(files))
			for _, file := range files {
				paths = append(paths, file.name)
			}
			if err := s.stageWebCommitPaths(ctx, workspace, paths); err != nil {
				return unavailable("could not stage the initial Lore files")
			}
			events, err := s.runLore(ctx, workspace, true, "commit", initialRepositoryCommit)
			if err != nil {
				return unavailable("could not commit the initial Lore files")
			}
			revision = ""
			for _, event := range events {
				var row struct {
					Repository, Branch, Revision, Parent string
				}
				if event.TagName == "revisionCommitRevision" && json.Unmarshal(event.Data, &row) == nil &&
					row.Repository == loreID && row.Branch == current.Branch && row.Parent == emptyLoreRevision && fullMergeHash(row.Revision, 64) {
					revision = row.Revision
					break
				}
			}
		case current.RevisionLocalNumber == 1:
			// The native commit can finish just before a crash or lost CLI
			// response. Recover it only if it contains exactly the intended files.
			if remoteBefore != emptyLoreRevision && remoteBefore != revision {
				return &apiError{status: http.StatusConflict, message: "the initial remote branch changed; it was not overwritten"}
			}
		default:
			return &apiError{status: http.StatusConflict, message: "initial files cannot replace an existing Lore revision"}
		}
		if !fullMergeHash(revision, 64) || !s.verifyRepositoryInitialTree(ctx, workspace, loreID, revision, files) {
			return unavailable("could not verify the initial Lore commit")
		}
		result := s.orm.WithContext(ctx).Model(&repositoryCreation{}).
			Where("repository_id = ? AND lease_id = ? AND initial_revision IS NULL", receipt.RepositoryID, receipt.LeaseID).
			Update("initial_revision", revision)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return unavailable("could not record the native initial commit for safe retry")
		}
	}
	if s.remote == "" || remoteBefore == revision {
		return nil
	}
	if remoteBefore != emptyLoreRevision {
		return &apiError{status: http.StatusConflict, message: "the initial remote branch changed; it was not overwritten"}
	}
	_, _ = s.mergeLore(ctx, workspace, token, false, "push")
	tip, err := remoteTip()
	if err != nil || tip != revision {
		return unavailable("could not verify the initial commit on the native Lore server")
	}
	return nil
}

// Verify immutable native bytes before publishing, including when recovering a
// commit whose positive CLI response was lost. A directory or a committed path
// outside of the requested set rejects recovery.
func (s *Server) verifyRepositoryInitialTree(ctx context.Context, workspace, loreID, revision string, files []repositoryInitialFile) bool {
	tree, err := initialRepositoryTree(files)
	if err != nil {
		return false
	}
	events, err := s.runLore(ctx, workspace, true, "repository", "dump", "--max-depth", strconv.Itoa(tree.depth), "--revision", revision)
	if err != nil {
		return false
	}
	err = walkPinnedRoot(events, loreID, revision, func(node pinnedRootNode) error {
		if directory, isDirectory := strings.CutSuffix(node.Name, "/"); isDirectory {
			if !tree.directories[directory] || node.Flags != 0 || node.Mode != 0 || !strings.HasPrefix(node.TypeData, "child ") {
				return errPinnedRootUnverified
			}
			delete(tree.directories, directory)
			return nil
		}
		data, ok := tree.files[node.Name]
		size := int64(len(data))
		// Initial files are created without executable permissions.
		if !ok || !node.boundedRegularFile(size) || *node.Size != size || node.Mode&0o7111 != 0 {
			return errPinnedRootUnverified
		}
		delete(tree.files, node.Name)
		return nil
	})
	if err != nil || len(tree.files) != 0 || len(tree.directories) != 0 {
		return false
	}
	for _, file := range files {
		expected := file.data
		extracted, err := s.fetchFileTemp(ctx, workspace, "", file.name, revision)
		if err != nil {
			return false
		}
		info, err := os.Stat(extracted.path)
		if err != nil || info.Size() != int64(len(expected)) {
			extracted.cleanup()
			return false
		}
		data, err := os.ReadFile(extracted.path)
		extracted.cleanup()
		if err != nil || !bytes.Equal(expected, data) {
			return false
		}
	}
	return true
}

type initialRepositoryPaths struct {
	files       map[string][]byte
	directories map[string]bool
	depth       int
}

func initialRepositoryTree(files []repositoryInitialFile) (initialRepositoryPaths, error) {
	tree := initialRepositoryPaths{files: make(map[string][]byte, len(files)), directories: make(map[string]bool), depth: 1}
	for _, file := range files {
		key, ok := portableZIPPath(file.name)
		top, _, _ := strings.Cut(key, "/")
		if !ok || top == ".lore" || tree.directories[file.name] {
			return initialRepositoryPaths{}, errBranchSnapshotTree
		}
		if _, duplicate := tree.files[file.name]; duplicate {
			return initialRepositoryPaths{}, errBranchSnapshotTree
		}
		tree.files[file.name] = file.data
		tree.depth = max(tree.depth, 1+strings.Count(file.name, "/"))
		for ancestor := path.Dir(file.name); ancestor != "."; ancestor = path.Dir(ancestor) {
			if _, isFile := tree.files[ancestor]; isFile {
				return initialRepositoryPaths{}, errBranchSnapshotTree
			}
			tree.directories[ancestor] = true
		}
	}
	return tree, nil
}

func writeRepositoryInitialFiles(workspace string, files []repositoryInitialFile) error {
	tree, err := initialRepositoryTree(files)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(workspace)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || name == "." {
			return err
		}
		if name == ".lore" && entry.IsDir() {
			return fs.SkipDir
		}
		if entry.IsDir() {
			if !tree.directories[name] {
				return errors.New("unexpected workspace directory")
			}
			return nil
		}
		expected, ok := tree.files[name]
		if !ok || !entry.Type().IsRegular() {
			return errors.New("unexpected workspace entry")
		}
		file, info, err := openSnapshotEntry(root, snapshotEntry{name, int64(len(expected))})
		if err != nil {
			return err
		}
		data, err := io.ReadAll(io.LimitReader(file, int64(len(expected))+1))
		_ = file.Close()
		if err != nil || info.Mode().Perm()&0o111 != 0 || !bytes.Equal(data, expected) {
			return errors.New("existing workspace file is not the expected template")
		}
		delete(tree.files, name)
		return nil
	}); err != nil {
		return err
	}
	for _, item := range files {
		data, pending := tree.files[item.name]
		if !pending {
			continue
		}
		if parent := path.Dir(item.name); parent != "." {
			if err := root.MkdirAll(parent, 0o755); err != nil {
				return err
			}
		}
		file, err := root.OpenFile(item.name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			return err
		}
		_, writeErr := file.Write(data)
		closeErr := file.Close()
		if err := errors.Join(writeErr, closeErr); err != nil {
			return err
		}
	}
	return nil
}
