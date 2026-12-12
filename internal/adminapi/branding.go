package adminapi

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"strconv"
	"sync"

	"github.com/Open-VCS/VersionLab/internal/instanceconfig"
)

func (s *server) configuredIcon() string {
	if s.opts.Configuration == nil {
		return ""
	}
	value, _ := s.opts.Configuration.Value(instanceconfig.IconKey).(string)
	return value
}

func iconURL(value string) string {
	if value == "" {
		return ""
	}
	return "/api/v1/instance/icon?v=" + iconDigest(value)
}

func iconDigest(value string) string {
	hash := sha256.Sum256([]byte(value))
	return hex.EncodeToString(hash[:])
}

// Cache only the current icon and its two bounded variants. A public request
// never decodes or scales the same configured icon twice.
type iconCache struct {
	sync.Mutex
	value    string
	media    string
	raw      []byte
	raster   image.Image
	variants map[int][]byte
}

func (c *iconCache) get(value string, size int) ([]byte, string, error) {
	c.Lock()
	defer c.Unlock()
	if c.value != value {
		raw, media, raster, err := instanceconfig.DecodeIcon(value)
		if err != nil {
			return nil, "", err
		}
		c.value, c.raw, c.media, c.raster = value, raw, media, raster
		c.variants = make(map[int][]byte, 2)
	}
	if size == 0 {
		return c.raw, c.media, nil
	}
	if c.variants[size] == nil {
		var buffer bytes.Buffer
		if err := png.Encode(&buffer, squareIcon(c.raster, size)); err != nil {
			return nil, "", err
		}
		c.variants[size] = buffer.Bytes()
	}
	return c.variants[size], "image/png", nil
}

func (s *server) getInstanceIcon(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	value := s.configuredIcon()
	params := r.URL.Query()
	if value == "" || (params.Has("v") && params.Get("v") != iconDigest(value)) {
		http.NotFound(w, r)
		return
	}
	n := 0
	if size := params.Get("size"); size != "" {
		switch size {
		case "192":
			n = 192
		case "512":
			n = 512
		default:
			http.NotFound(w, r)
			return
		}
	}
	raw, media, err := s.branding.get(value, n)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", media)
	w.Header().Set("Content-Length", strconv.Itoa(len(raw)))
	_, _ = w.Write(raw)
}

// PWA icons must be square; center the aspect-preserving raster on a
// transparent canvas. A fixed output dimension also bounds conversion.
func squareIcon(src image.Image, size int) image.Image {
	dst := image.NewNRGBA(image.Rect(0, 0, size, size))
	b := src.Bounds()
	w, h := size, size
	if b.Dx() > b.Dy() {
		h = max(1, size*b.Dy()/b.Dx())
	} else {
		w = max(1, size*b.Dx()/b.Dy())
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dst.Set((size-w)/2+x, (size-h)/2+y, src.At(b.Min.X+x*b.Dx()/w, b.Min.Y+y*b.Dy()/h))
		}
	}
	return dst
}

type manifestIcon struct {
	Src     string `json:"src"`
	Sizes   string `json:"sizes"`
	Type    string `json:"type"`
	Purpose string `json:"purpose"`
}

func (s *server) getInstanceManifest(w http.ResponseWriter, _ *http.Request) {
	icons := []manifestIcon{
		{"branding/versionlab-192.png", "192x192", "image/png", "any"},
		{"branding/versionlab-512.png", "512x512", "image/png", "any maskable"},
	}
	if url := iconURL(s.configuredIcon()); url != "" {
		icons = []manifestIcon{
			{url + "&size=192", "192x192", "image/png", "any"},
			{url + "&size=512", "512x512", "image/png", "any"},
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/manifest+json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"id": "./", "name": "VersionLab", "short_name": "VersionLab",
		"description": "A self-hosted forge for Lore repositories.",
		"start_url":   "./", "scope": "./", "display": "standalone",
		"background_color": "#0b0d10", "theme_color": "#0b0d10", "icons": icons,
	})
}
