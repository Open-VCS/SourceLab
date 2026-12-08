package repoapi

import (
	"context"
	"encoding/json"
	"image"
	_ "image/jpeg" // Standard decoders for the bounded comparison preview.
	_ "image/png"
	"io"
	"net/http"
	"path"
	"strings"
)

const (
	maxRasterPreviewBytes  = 8 << 20
	maxRasterPreviewPixels = 16 << 20
	maxRasterPreviewAxis   = 8192
)

var rasterPreviewSlots = make(chan struct{}, 4)

func comparisonRasterMIME(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	default:
		return ""
	}
}

func rasterPreviewStatus(data io.Reader, media string, size int64) int {
	if media == "" {
		return http.StatusUnsupportedMediaType
	}
	if size > maxRasterPreviewBytes {
		return http.StatusRequestEntityTooLarge
	}
	cfg, format, err := image.DecodeConfig(io.LimitReader(data, size))
	if err != nil || "image/"+format != media || cfg.Width < 1 || cfg.Height < 1 {
		return http.StatusUnsupportedMediaType
	}
	if cfg.Width > maxRasterPreviewAxis || cfg.Height > maxRasterPreviewAxis ||
		cfg.Width > maxRasterPreviewPixels/cfg.Height {
		return http.StatusRequestEntityTooLarge
	}
	return http.StatusOK
}

// Read Lore's tracked size at the exact pin, not the local workspace size.
// The bounded raw handler checks the hydrated size again before serving.
func (s *Server) pinnedRasterFileSize(ctx context.Context, dir, user, name, revision string) (int64, error) {
	args := []string{"file", "info", "--revision", revision, "--", name}
	events, err := s.runLore(ctx, dir, true, args...)
	if err != nil && s.remote != "" {
		if token, tokenErr := s.accessToken(ctx, user); tokenErr == nil {
			events, err = s.runMirrorLore(ctx, dir, token, false, args...)
		}
	}
	if err != nil {
		return 0, loreFailure(err)
	}
	var result *int64
	for _, event := range events {
		if event.TagName != "fileInfo" {
			continue
		}
		var file struct {
			Path          string
			IsFile, IsDir bool
			Size          *int64
		}
		if json.Unmarshal(event.Data, &file) != nil || result != nil || file.Path != name || !file.IsFile ||
			file.IsDir || file.Size == nil || *file.Size < 0 {
			return 0, &apiError{http.StatusUnsupportedMediaType, "unable to verify the pinned image"}
		}
		result = file.Size
	}
	if result == nil {
		return 0, &apiError{http.StatusNotFound, "pinned image not found"}
	}
	return *result, nil
}
