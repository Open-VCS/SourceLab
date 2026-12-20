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
	"unicode/utf8"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/mirrorbridge"
	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

var branchSnapshotSlots = make(chan struct{}, 2)
var errBranchSnapshotSize = errors.New("snapshot exceeds the configured ZIP download limits")
var errBranchSnapshotTree = errors.New("this snapshot contains an unsupported or unverifiable Lore tree")

type branchSnapshotLore interface {
	BinaryPath() string
	MirrorReadEnvironment(string, string) []string
	RunMirrorTransfer(context.Context, string, string, ...string) error
}

type branchSnapshot struct {
	files     []snapshotEntry
	bytes     uint64
	paths     int
	pathBytes int
}

type snapshotEntry struct {
	name string
	size int64
}

func portableZIPPath(name string) (string, bool) {
	if !utf8.ValidString(name) || len(name) > 4096 || strings.Count(name, "/") >= 64 || !validRepositoryPath(name) || strings.IndexFunc(name, unicode.IsControl) >= 0 ||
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

// Count explicit and implicit paths, and detect case/normalization aliases
// in ancestor names even when the server omits explicit directory nodes.
type snapshotPath struct {
	name                string
	directory, explicit bool
}

func snapshotPathBudget(policy instanceconfig.SnapshotDownloadPolicy) int {
	// Retain the historical default, scaling metadata only when an
	// operator increases the maximum number of paths.
	return max(16<<20, policy.MaxPaths*512)
}

func branchSnapshotManifest(walk func(func(string, json.RawMessage) error) error, revision string, policy instanceconfig.SnapshotDownloadPolicy) (branchSnapshot, error) {
	begin, end := false, false
	var snapshot branchSnapshot
	seen := make(map[string]snapshotPath)
	pathBudget := snapshotPathBudget(policy)
	err := walk(func(tag string, data json.RawMessage) error {
		switch tag {
		case "repositoryDumpBegin":
			var row struct{ Revision string }
			if begin || json.Unmarshal(data, &row) != nil || !strings.EqualFold(row.Revision, revision) {
				return errBranchSnapshotTree
			}
			begin = true
		case "repositoryStateDumpNode":
			var row struct {
				Name, TypeData string
				Size           uint64
				Flags, Mode    uint32
			}
			if !begin || end || json.Unmarshal(data, &row) != nil || row.Flags&^uint32(0x5) != 0 {
				return errBranchSnapshotTree
			}
			directory := strings.HasPrefix(row.TypeData, "child ") && strings.HasSuffix(row.Name, "/") && row.Flags&1 == 0
			name := strings.TrimSuffix(row.Name, "/")
			normalized, ok := portableZIPPath(name)
			root, _, _ := strings.Cut(normalized, "/")
			if !ok || root == ".lore" {
				return errBranchSnapshotTree
			}
			for candidate, key, direct := name, normalized, true; ; direct = false {
				isDir := !direct || directory
				prior, exists := seen[key]
				if exists && (prior.name != candidate || prior.directory != isDir || direct && prior.explicit) {
					return errBranchSnapshotTree
				}
				if !exists {
					snapshot.pathBytes += len(candidate) + len(key)
					if len(seen) >= policy.MaxPaths || snapshot.pathBytes > pathBudget {
						return errBranchSnapshotSize
					}
				}
				seen[key] = snapshotPath{candidate, isDir, direct || prior.explicit}
				last := strings.LastIndexByte(candidate, '/')
				if last < 0 {
					break
				}
				candidate, key = candidate[:last], key[:strings.LastIndexByte(key, '/')]
			}
			if directory {
				return nil
			}
			if name != row.Name || !strings.HasPrefix(row.TypeData, "addr ") || row.Mode > 0x1fff {
				return errBranchSnapshotTree
			}
			if row.Size > policy.MaxBytes-snapshot.bytes {
				return errBranchSnapshotSize
			}
			snapshot.bytes += row.Size
			snapshot.files = append(snapshot.files, snapshotEntry{name, int64(row.Size)})
		case "repositoryDumpEnd":
			if !begin || end {
				return errBranchSnapshotTree
			}
			end = true
		}
		return nil
	})
	if err != nil {
		return branchSnapshot{}, err
	}
	if !begin || !end {
		return branchSnapshot{}, errBranchSnapshotTree
	}
	snapshot.paths = len(seen)
	slices.SortFunc(snapshot.files, func(a, b snapshotEntry) int { return strings.Compare(a.name, b.name) })
	return snapshot, nil
}

type snapshotReader struct {
	ctx context.Context
	io.Reader
}

func (r snapshotReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.Reader.Read(p)
}

type snapshotWriter struct {
	io.Writer
	left int64
}

func (w *snapshotWriter) Write(p []byte) (int, error) {
	if int64(len(p)) > w.left {
		return 0, errBranchSnapshotSize
	}
	n, err := w.Writer.Write(p)
	w.left -= int64(n)
	return n, err
}

// openSnapshotEntry shares rooted checkout verification with consumers of a
// bounded native tree. Return the opened descriptor, not a path to reopen.
func openSnapshotEntry(root *os.Root, entry snapshotEntry) (*os.File, os.FileInfo, error) {
	for parent := filepath.Dir(entry.name); parent != "."; parent = filepath.Dir(parent) {
		info, err := root.Lstat(parent)
		if err != nil || !info.IsDir() {
			return nil, nil, errBranchSnapshotTree
		}
	}
	before, err := root.Lstat(entry.name)
	if err != nil || !before.Mode().IsRegular() || before.Size() != entry.size {
		return nil, nil, errBranchSnapshotTree
	}
	file, err := root.Open(entry.name)
	if err != nil {
		return nil, nil, err
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != entry.size || !os.SameFile(before, info) {
		_ = file.Close()
		return nil, nil, errBranchSnapshotTree
	}
	return file, info, nil
}

func zipBranchSnapshot(ctx context.Context, dst io.Writer, dir string, files []snapshotEntry, archiveBytes uint64) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	z := zip.NewWriter(&snapshotWriter{Writer: dst, left: int64(archiveBytes)})
	for _, entry := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		file, info, err := openSnapshotEntry(root, entry)
		if err != nil {
			return err
		}
		header, err := zip.FileInfoHeader(info)
		if err != nil {
			_ = file.Close()
			return err
		}
		header.Name = entry.name
		header.Method = zip.Deflate
		out, err := z.CreateHeader(header)
		if err != nil {
			_ = file.Close()
			return err
		}
		n, err := io.Copy(out, io.LimitReader(snapshotReader{ctx, file}, entry.size+1))
		_ = file.Close()
		if err != nil {
			return err
		}
		if n != entry.size {
			return errBranchSnapshotTree
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return z.Close()
}

// Reset the write deadline as each block is sent. Slow progressing
// downloads are allowed, but a stalled peer cannot retain a slot and archive.
type snapshotResponse struct {
	http.ResponseWriter
	controller *http.ResponseController
}

func (w snapshotResponse) Write(p []byte) (int, error) {
	_ = w.controller.SetWriteDeadline(time.Now().Add(30 * time.Second))
	return w.ResponseWriter.Write(p)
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
	cli, ok := s.lore.(branchSnapshotLore)
	if !ok {
		fail(w, r, http.StatusServiceUnavailable, "native Lore snapshot streaming unavailable")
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
	policy := s.configuration.SnapshotDownloads()
	ctx, cancel := context.WithTimeout(r.Context(), policy.PreparationTimeout)
	defer cancel()
	workspace, err := s.repositoryWorkspace(ctx, repo)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "repository storage is unavailable")
		return
	}
	token, err := s.accessToken(ctx, user)
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "native Lore credential unavailable")
		return
	}
	// The managed server's private operation scratch is outside backup
	// roots. Embedded servers without that workspace retain the root fallback.
	scratch := s.mirrorWorkspace
	if scratch == "" {
		scratch = s.root
	}
	staging, err := os.MkdirTemp(scratch, ".branch-download-")
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "unable to prepare ZIP staging")
		return
	}
	var releaseDisk func()
	defer func() {
		_ = os.RemoveAll(staging)
		if releaseDisk != nil {
			releaseDisk()
		}
	}()
	pin := id + "@" + revision
	snapshot, err := branchSnapshotManifest(func(visit func(string, json.RawMessage) error) error {
		env := cli.MirrorReadEnvironment(staging, token)
		return mirrorbridge.WalkRemoteLoreDump(ctx, cli.BinaryPath(), workspace, pin, env, visit)
	}, revision, policy)
	if err != nil {
		status, message := http.StatusServiceUnavailable, "unable to read the pinned Lore tree"
		if errors.Is(err, errBranchSnapshotSize) {
			status = http.StatusRequestEntityTooLarge
			message = fmt.Sprintf("%s (%d tracked bytes, %d paths, or %d bytes of path metadata)", errBranchSnapshotSize, policy.MaxBytes, policy.MaxPaths, snapshotPathBudget(policy))
		} else if errors.Is(err, errBranchSnapshotTree) {
			status, message = http.StatusConflict, errBranchSnapshotTree.Error()
		}
		fail(w, r, status, message)
		return
	}
	archiveBytes := snapshot.archiveBudget()
	guarded, release, err := reserveSnapshotDisk(ctx, staging, snapshot.diskBudget(archiveBytes))
	if err != nil {
		fail(w, r, http.StatusInsufficientStorage, errSnapshotDisk.Error())
		return
	}
	// The deferred cleanup removes staging before freeing its disk budget.
	releaseDisk = release
	ctx = guarded
	if ctx.Err() != nil {
		fail(w, r, http.StatusServiceUnavailable, "ZIP staging did not finish")
		return
	}
	// Mint a fresh native credential for the potentially longer clone.
	token, err = s.accessToken(ctx, user)
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "native Lore credential unavailable")
		return
	}
	dir := filepath.Join(staging, "clone")
	// --max-size is the private native store's compaction threshold, NOT
	// a disk quota. Tracked bytes and final ZIP bytes are bounded separately.
	err = cli.RunMirrorTransfer(ctx, staging, token, "--no-block", "clone", "--revision", pin,
		"--max-size", fmt.Sprint(max(2*uint64(instanceconfig.DefaultSnapshotMaxBytes), 2*snapshot.bytes)), s.remoteURL(repo), dir)
	if errors.Is(context.Cause(ctx), errSnapshotDisk) {
		fail(w, r, http.StatusInsufficientStorage, errSnapshotDisk.Error())
		return
	}
	if err != nil || !mergeCloneMatches(dir, repo) {
		fail(w, r, http.StatusServiceUnavailable, "Lore could not materialize the pinned tree")
		return
	}
	events, err := s.mergeLore(ctx, dir, "", true, "branch", "list")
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
	err = zipBranchSnapshot(ctx, archive, dir, snapshot.files, archiveBytes)
	if errors.Is(context.Cause(ctx), errSnapshotDisk) {
		fail(w, r, http.StatusInsufficientStorage, errSnapshotDisk.Error())
		return
	}
	if errors.Is(err, errBranchSnapshotSize) {
		fail(w, r, http.StatusRequestEntityTooLarge, "compressed ZIP exceeds the archive staging limit")
		return
	}
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "the native checkout could not be verified for ZIP download")
		return
	}
	// Surface deferred filesystem write failures before committing HTTP
	// headers, rather than serving an apparently successful partial ZIP.
	syncErr := archive.Sync()
	if errors.Is(context.Cause(ctx), errSnapshotDisk) {
		fail(w, r, http.StatusInsufficientStorage, errSnapshotDisk.Error())
		return
	}
	if syncErr != nil || ctx.Err() != nil {
		fail(w, r, http.StatusServiceUnavailable, "ZIP staging did not finish")
		return
	}
	if _, err := archive.Seek(0, io.SeekStart); err != nil {
		fail(w, r, http.StatusInternalServerError, "unable to read ZIP output")
		return
	}
	// Preparation can take minutes. Recheck current view permissions and
	// native identity before releasing any bytes.
	_, current, ok := s.workbenchRepo(w, r)
	if !ok {
		return
	}
	if current.StorageID != repo.StorageID || current.ProvisioningState != "active" || !mergeCloneMatches(dir, current) {
		fail(w, r, http.StatusConflict, "repository changed while preparing the ZIP")
		return
	}
	if errors.Is(context.Cause(ctx), errSnapshotDisk) {
		fail(w, r, http.StatusInsufficientStorage, errSnapshotDisk.Error())
		return
	}
	if ctx.Err() != nil {
		fail(w, r, http.StatusServiceUnavailable, "ZIP staging did not finish")
		return
	}
	name := current.Slug + "-" + strings.ToLower(revision[:12]) + ".zip"
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
	controller := http.NewResponseController(w)
	if controller.SetWriteDeadline(time.Now().Add(30*time.Second)) == nil {
		defer func() { _ = controller.SetWriteDeadline(time.Time{}) }()
		w = snapshotResponse{w, controller}
	}
	http.ServeContent(w, r, name, time.Time{}, archive)
}
