package repoapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

func (s *Server) stagePublicCodeFile(ctx context.Context, reader publicCodeReader, v *publicCodeView, node publicCodeNode) (*loreFileRead, error) {
	// The own-tree manifest, not a user-supplied revision or linked resource,
	// supplies both the path and size. The temporary output is separate from tracked paths.
	root, err := os.MkdirTemp(reader.Workdir, ".sourcelab-file-")
	if err != nil {
		return nil, err
	}
	f := &loreFileRead{root: root, path: filepath.Join(root, "content")}
	if node.Size > maxRasterPreviewBytes {
		child, release, err := reserveSnapshotDisk(ctx, reader.Workdir, 2*uint64(node.Size))
		if err != nil {
			f.cleanup()
			return nil, err
		}
		defer release()
		ctx = child
	}
	_, err = s.publicCodeRun(ctx, reader, "file", "write", "--path="+node.Path, "--revision", v.branch.ID+"@"+v.branch.Revision, "--output", f.path)
	if err == nil {
		var fi os.FileInfo
		fi, err = os.Lstat(f.path)
		if err == nil && (!fi.Mode().IsRegular() || fi.Size() != node.Size) {
			err = errPinnedRootUnverified
		}
	}
	if err != nil {
		f.cleanup()
		return nil, err
	}
	return f, nil
}

func (s *Server) publicCodePrefix(ctx context.Context, v *publicCodeView, node publicCodeNode) ([]byte, error) {
	return s.publicCodeCachedFile(ctx, v, node, "file-bytes", publicCodeMaxItemBytes)
}

func (s *Server) publicCodeCachedFile(ctx context.Context, v *publicCodeView, node publicCodeNode, kind string, limit int64) ([]byte, error) {
	if node.Size > maxRasterPreviewBytes {
		return nil, &apiError{413, "file is too large for automatic preview; download the original"}
	}
	return s.publicCodeBytes(ctx, v.scope, v.branch, kind, node.Path, func(ctx context.Context, reader publicCodeReader) ([]byte, error) {
		f, err := s.stagePublicCodeFile(ctx, reader, v, node)
		if err != nil {
			return nil, err
		}
		defer f.cleanup()
		fd, err := os.Open(f.path)
		if err != nil {
			return nil, err
		}
		defer fd.Close()
		// Small originals can serve raw and normal views. For a large original
		// keep the same bounded preview prefix; explicit downloads stream on disk.
		return io.ReadAll(io.LimitReader(fd, min(node.Size, limit)))
	})
}

func (s *Server) servePublicFile(w http.ResponseWriter, r *http.Request, user string, v *publicCodeView) {
	node, err := s.publicCodeFileNode(r.Context(), v, r.URL.Query().Get("path"))
	if err != nil {
		writePublicCodeError(w, r, err)
		return
	}
	if plugin := assetCandidatePlugin(node.Path); r.URL.Query().Get("view") == "asset-metadata" && plugin != "" {
		data, err := json.Marshal(assetMetadataResponse{View: "asset-metadata", Path: node.Path, Revision: v.branch.Revision, Size: node.Size, PreviewPlugin: plugin})
		s.sendPublicCodeJSON(w, r, user, v, data, err)
		return
	}
	data, err := s.publicCodePrefix(r.Context(), v, node)
	if err != nil {
		writePublicCodeError(w, r, err)
		return
	}
	preview := data[:min(len(data), maxFilePreviewBytes)]
	result, err := json.Marshal(formatBrowseFile(preview, node.Size, node.Size > maxFilePreviewBytes, node.Path, v.branch.Revision))
	s.sendPublicCodeJSON(w, r, user, v, result, err)
}

func (s *Server) servePublicRaw(w http.ResponseWriter, r *http.Request, user string, v *publicCodeView, preview string) {
	node, err := s.publicCodeFileNode(r.Context(), v, r.URL.Query().Get("path"))
	if err != nil {
		writePublicCodeError(w, r, err)
		return
	}
	if preview != "" {
		if !fullMergeHash(r.URL.Query().Get("revision"), 64) {
			fail(w, r, 422, "image previews require an exact revision")
			return
		}
		if !supportedRawImagePreview(node.Path, preview) {
			fail(w, r, 415, "unsupported image preview format")
			return
		}
		if node.Size > rawPreviewByteLimit(node.Path, preview) {
			fail(w, r, 413, "image exceeds the preview render limit")
			return
		}
	}
	if node.Size <= publicCodeMaxItemBytes || preview != "" {
		kind, limit := "file-bytes", int64(publicCodeMaxItemBytes)
		if node.Size > limit {
			kind, limit = "preview-bytes", maxRasterPreviewBytes
		}
		data, err := s.publicCodeCachedFile(r.Context(), v, node, kind, limit)
		if err != nil {
			writePublicCodeError(w, r, err)
			return
		}
		if s.publicCodeCurrent(w, r, user, v) {
			serveBrowseRaw(w, r, bytes.NewReader(data), node.Path, preview, node.Size)
		}
		return
	}
	var staged *loreFileRead
	err = s.withPublicCodeReader(r.Context(), v.scope, func(ctx context.Context, reader publicCodeReader) error {
		var err error
		staged, err = s.stagePublicCodeFile(ctx, reader, v, node)
		return err
	})
	if staged != nil {
		defer staged.cleanup()
	}
	if err != nil {
		writePublicCodeError(w, r, err)
		return
	}
	if !s.publicCodeCurrent(w, r, user, v) {
		return
	}
	fd, err := os.Open(staged.path)
	if err != nil {
		writePublicCodeError(w, r, err)
		return
	}
	defer fd.Close()
	serveBrowseRaw(w, r, fd, node.Path, preview, node.Size)
}

var readmeNames = []string{"README.md", "readme.md", "README.rst", "README.txt", "README"}

// Only a complete, exact directory manifest proves a README is absent. Native
// I/O failure must not look like a missing README or trigger fallback to HEAD.
func (s *Server) publicCodeReadme(ctx context.Context, v *publicCodeView, dir string) (readmeResponse, error) {
	nodes, err := s.publicCodeDirectory(ctx, v, dir)
	if err != nil {
		return readmeResponse{}, err
	}
	for _, name := range readmeNames {
		wanted := path.Join(dir, name)
		for _, n := range nodes {
			if n.Path != wanted || !n.Regular {
				continue
			}
			data, err := s.publicCodePrefix(ctx, v, n)
			if err != nil {
				return readmeResponse{}, err
			}
			data = data[:min(len(data), maxFilePreviewBytes)]
			if len(data) == 0 || bytes.Contains(data, []byte{0}) {
				continue
			}
			if n.Size > maxFilePreviewBytes {
				data = trimPartialRune(data)
			}
			return readmeResponse{Content: string(data), Path: wanted, Revision: v.branch.Revision}, nil
		}
	}
	return readmeResponse{}, &apiError{404, "README not found"}
}

func (s *Server) warmPublicCodeRoot(ctx context.Context, scope publicCodeScope, branch workbenchBranch) {
	// This call warms the root directory and selected README using exactly the
	// request loaders; no user traffic, current user or caller-token is needed.
	_, _ = s.publicCodeReadme(ctx, &publicCodeView{scope, branch, branch.ID}, "")
}

func (s *Server) servePublicReadme(w http.ResponseWriter, r *http.Request, user string, v *publicCodeView) {
	data, err := s.publicCodeReadme(r.Context(), v, r.URL.Query().Get("path"))
	if err != nil {
		writePublicCodeError(w, r, err)
		return
	}
	body, err := json.Marshal(data)
	s.sendPublicCodeJSON(w, r, user, v, body, err)
}

func (s *Server) servePublicHistory(w http.ResponseWriter, r *http.Request, user string, v *publicCodeView, limit int, limitString string) {
	if v.branch.Revision == "" {
		data, err := json.Marshal(historyResponse{Entries: []historyEntryResponse{}})
		s.sendPublicCodeJSON(w, r, user, v, data, err)
		return
	}
	data, err := s.publicCodeBytes(r.Context(), v.scope, v.branch, "history", limitString, func(ctx context.Context, reader publicCodeReader) ([]byte, error) {
		events, err := s.publicCodeRun(ctx, reader, "history", "--revision", v.branch.ID+"@"+v.branch.Revision, limitString)
		if err != nil {
			return nil, err
		}
		// Verify the actual start, rather than labelling ambient-branch history
		// with a pin supplied by the request.
		found := false
		for _, ev := range events {
			if ev.TagName != "revisionHistoryEntry" {
				continue
			}
			var row loreHistoryEntry
			if json.Unmarshal(ev.Data, &row) != nil || !fullMergeHash(row.Revision, 64) || (!found && !strings.EqualFold(v.branch.Revision, row.Revision)) {
				return nil, errPinnedRootUnverified
			}
			found = true
		}
		if !found {
			return nil, errors.New("empty history for a verified branch head")
		}
		return json.Marshal(s.projectBrowseHistory(ctx, events, limit))
	})
	s.sendPublicCodeJSON(w, r, user, v, data, err)
}
