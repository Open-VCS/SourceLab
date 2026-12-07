package repoapi

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

const branchSnapshotBytes = 64 << 20
const branchSnapshotFiles = 4096

var branchSnapshotSlots = make(chan struct{}, 2)
var errBranchSnapshotSize = errors.New("snapshot exceeds the 64 MiB or 4,096-file download limit")
var errBranchSnapshotTree = errors.New("this snapshot contains an unsupported or unverifiable Lore tree")

type snapshotEntry struct {
	name string
	size int64
}

func portableZIPPath(name string) (string, bool) {
	if !validRepositoryPath(name) || strings.IndexFunc(name, unicode.IsControl) >= 0 ||
		strings.ContainsAny(name, `:"<>|?*`) {
		return "", false
	}
	fold := cases.Fold()
	for _, part := range strings.Split(name, "/") {
		if strings.TrimRight(part, " .") != part {
			return "", false
		}
		stem, _, _ := strings.Cut(strings.ToUpper(part), ".")
		stem = strings.TrimRight(stem, " ")
		if slices.Contains([]string{"CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$"}, stem) {
			return "", false
		}
		if chars := []rune(stem); len(chars) == 4 &&
			(strings.HasPrefix(stem, "COM") || strings.HasPrefix(stem, "LPT")) &&
			strings.ContainsRune("123456789¹²³", chars[3]) {
			return "", false
		}
	}
	return norm.NFC.String(fold.String(name)), true
}

func branchSnapshotManifest(events []loreEvent, revision string) ([]snapshotEntry, error) {
	begin, end := false, false
	var files []snapshotEntry
	seen := make(map[string]bool)
	var bytes uint64
	for _, event := range events {
		switch event.TagName {
		case "repositoryDumpBegin":
			var row struct{ Revision string }
			if begin || json.Unmarshal(event.Data, &row) != nil || !strings.EqualFold(row.Revision, revision) {
				return nil, errBranchSnapshotTree
			}
			begin = true
		case "repositoryStateDumpNode":
			var row struct {
				Name, TypeData string
				Size           uint64
				Flags, Mode    uint32
			}
			if !begin || end || json.Unmarshal(event.Data, &row) != nil || row.Flags&2 != 0 {
				return nil, errBranchSnapshotTree
			}
			directory := strings.HasPrefix(row.TypeData, "child ")
			name := strings.TrimSuffix(row.Name, "/")
			normalized, ok := portableZIPPath(name)
			root, _, _ := strings.Cut(normalized, "/")
			// Reject aliases on case-insensitive or normalizing file systems,
			// Windows device paths, and the native client's checkout metadata.
			if !ok || root == ".lore" || seen[normalized] {
				return nil, errBranchSnapshotTree
			}
			seen[normalized] = true
			if len(seen) > branchSnapshotFiles {
				return nil, errBranchSnapshotSize
			}
			if directory {
				continue
			}
			if !strings.HasPrefix(row.TypeData, "addr ") || row.Mode&0o170000 != 0 && row.Mode&0o170000 != 0o100000 {
				return nil, errBranchSnapshotTree
			}
			if row.Size > branchSnapshotBytes-bytes {
				return nil, errBranchSnapshotSize
			}
			bytes += row.Size
			files = append(files, snapshotEntry{name, int64(row.Size)})
		case "repositoryDumpEnd":
			if !begin || end {
				return nil, errBranchSnapshotTree
			}
			end = true
		}
	}
	if !begin || !end {
		return nil, errBranchSnapshotTree
	}
	slices.SortFunc(files, func(a, b snapshotEntry) int { return strings.Compare(a.name, b.name) })
	return files, nil
}

func zipBranchSnapshot(ctx context.Context, dst io.Writer, dir string, files []snapshotEntry) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	z := zip.NewWriter(dst)
	for _, entry := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		for parent := filepath.Dir(entry.name); parent != "."; parent = filepath.Dir(parent) {
			info, err := root.Lstat(parent)
			if err != nil || !info.IsDir() {
				return errBranchSnapshotTree
			}
		}
		info, err := root.Lstat(entry.name)
		if err != nil || !info.Mode().IsRegular() || info.Size() != entry.size {
			return errBranchSnapshotTree
		}
		header, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		header.Name = entry.name
		header.Method = zip.Deflate
		out, err := z.CreateHeader(header)
		if err != nil {
			return err
		}
		file, err := root.Open(entry.name)
		if err != nil {
			return err
		}
		n, err := io.Copy(out, io.LimitReader(file, entry.size+1))
		_ = file.Close()
		if err != nil {
			return err
		}
		if n != entry.size {
			return errBranchSnapshotTree
		}
	}
	return z.Close()
}

func (s *Server) downloadBranchSnapshot(w http.ResponseWriter, r *http.Request) {
	user, repo, ok := s.workbenchRepo(w, r)
	if !ok || !s.requireLore(w, r) {
		return
	}
	if s.remote == "" || repo.ProvisioningState != "active" {
		fail(w, r, http.StatusConflict, "ZIP snapshots require an active native repository")
		return
	}
	id, revision := r.PathValue("branch_id"), r.URL.Query().Get("revision")
	if !fullMergeHash(id, 32) || !fullMergeHash(revision, 64) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid branch or revision")
		return
	}
	select {
	case branchSnapshotSlots <- struct{}{}:
		defer func() { <-branchSnapshotSlots }()
	default:
		fail(w, r, http.StatusServiceUnavailable, "snapshot downloads are busy; try again shortly")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	workspace, err := s.repositoryWorkspace(ctx, repo)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "repository storage is unavailable")
		return
	}
	pin := id + "@" + revision
	events, err := s.runLoreLimited(ctx, workspace, user, false, "--remote", "repository", "dump", "--revision", pin)
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "unable to read the pinned Lore tree within the download limit")
		return
	}
	files, err := branchSnapshotManifest(events, revision)
	if err != nil {
		status := http.StatusConflict
		if errors.Is(err, errBranchSnapshotSize) {
			status = http.StatusRequestEntityTooLarge
		}
		fail(w, r, status, err.Error())
		return
	}
	token, err := s.accessToken(ctx, user)
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "native Lore credential unavailable")
		return
	}
	staging, err := os.MkdirTemp(s.root, ".branch-download-")
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "unable to prepare ZIP staging")
		return
	}
	defer os.RemoveAll(staging)
	dir := filepath.Join(staging, "clone")
	_, err = s.mergeLore(ctx, staging, token, false, "clone", "--revision", pin,
		"--max-size", fmt.Sprint(2*branchSnapshotBytes), s.remoteURL(repo), dir)
	if err != nil || !mergeCloneMatches(dir, repo) {
		fail(w, r, http.StatusServiceUnavailable, "Lore could not materialize the pinned tree")
		return
	}
	events, err = s.mergeLore(ctx, dir, "", true, "branch", "list")
	if err != nil || !hasMergeBranch(events, id, revision) {
		fail(w, r, http.StatusServiceUnavailable, "the native checkout did not match the requested revision")
		return
	}
	archive, err := os.CreateTemp(staging, "snapshot-*.zip")
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "unable to prepare ZIP output")
		return
	}
	defer archive.Close()
	err = zipBranchSnapshot(ctx, archive, dir, files)
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "the native checkout could not be verified for ZIP download")
		return
	}
	if _, err := archive.Seek(0, io.SeekStart); err != nil {
		fail(w, r, http.StatusInternalServerError, "unable to read ZIP output")
		return
	}
	name := repo.Slug + "-" + strings.ToLower(revision[:12]) + ".zip"
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, name, time.Time{}, archive)
}
