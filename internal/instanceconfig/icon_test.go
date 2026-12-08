package instanceconfig

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
)

func TestDecodeIcon(t *testing.T) {
	pngData := func(w, h int) []byte {
		var out bytes.Buffer
		if err := png.Encode(&out, image.NewNRGBA(image.Rect(0, 0, w, h))); err != nil {
			t.Fatal(err)
		}
		return out.Bytes()
	}
	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, image.NewNRGBA(image.Rect(0, 0, 6, 8)), nil); err != nil {
		t.Fatal(err)
	}
	wrap := func(mime string, raw []byte) string {
		return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(raw)
	}
	valid := pngData(5, 6)
	cases := []struct {
		value, format string
		width         int
		rejected      bool
	}{
		{"", "", 0, false},
		{wrap("image/png", valid), "image/png", 5, false},
		{wrap("image/jpeg", jpg.Bytes()), "image/jpeg", 6, false},
		{"https://example.com/icon.png", "", 0, true},
		{wrap("image/svg+xml", []byte("<svg/>")), "", 0, true},
		{wrap("image/png", jpg.Bytes()), "", 0, true},
		{wrap("image/jpeg", valid), "", 0, true},
		{wrap("image/png", valid[:len(valid)/2]), "", 0, true},
		{"data:image/png;base64,ZX!9", "", 0, true},
		{"data:image/png;base64,\r\n" + base64.StdEncoding.EncodeToString(valid), "", 0, true},
		{wrap("image/png", append(valid, []byte(strings.Repeat("x", MaxIconBytes))...)), "", 0, true},
		{wrap("image/png", pngData(1, MaxIconDimension+1)), "", 0, true},
	}
	for i, tc := range cases {
		_, media, raster, err := DecodeIcon(tc.value)
		if tc.rejected != (err != nil) || (!tc.rejected && media != tc.format) ||
			(tc.width != 0 && (raster == nil || raster.Bounds().Dx() != tc.width)) {
			t.Errorf("case %d: media=%q err=%v", i, media, err)
		}
	}
}
