package instanceconfig

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"strings"
)

const (
	IconKey          = "instance.icon"
	MaxIconBytes     = 64 << 10
	MaxIconDimension = 512
)

// DecodeIcon accepts only bounded PNG and JPEG rasters. Read dimensions before
// decoding pixels, so even a tiny compressed file cannot allocate a huge image.
func DecodeIcon(value string) ([]byte, string, image.Image, error) {
	if value == "" {
		return nil, "", nil, nil
	}
	header, encoded, ok := strings.Cut(value, ",")
	if !ok || (header != "data:image/png;base64" && header != "data:image/jpeg;base64") {
		return nil, "", nil, errors.New("must be a PNG or JPEG base64 data URI, or empty")
	}
	if len(encoded) > base64.StdEncoding.EncodedLen(MaxIconBytes) {
		return nil, "", nil, errors.New("must be at most 64 KiB")
	}
	if strings.ContainsAny(encoded, "\r\n") {
		return nil, "", nil, errors.New("must use base64 on one line")
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil || len(raw) == 0 {
		return nil, "", nil, errors.New("must contain valid padded base64 image data")
	}
	if len(raw) > MaxIconBytes {
		return nil, "", nil, errors.New("must be at most 64 KiB")
	}
	contentType, configure, decode := "image/png", png.DecodeConfig, png.Decode
	if header == "data:image/jpeg;base64" {
		contentType, configure, decode = "image/jpeg", jpeg.DecodeConfig, jpeg.Decode
	}
	config, err := configure(bytes.NewReader(raw))
	if err != nil {
		return nil, "", nil, errors.New("must match the declared image type")
	}
	if config.Width < 1 || config.Height < 1 || config.Width > MaxIconDimension || config.Height > MaxIconDimension {
		return nil, "", nil, errors.New("dimensions must be between 1 and 512 pixels on each axis")
	}
	raster, err := decode(bytes.NewReader(raw))
	if err != nil {
		return nil, "", nil, errors.New("must contain a complete, decodable image")
	}
	return raw, contentType, raster, nil
}

func validateIcon(v any) error {
	_, _, _, err := DecodeIcon(v.(string))
	return err
}
