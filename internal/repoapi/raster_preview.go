package repoapi

import (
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
