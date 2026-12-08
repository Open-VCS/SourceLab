package backup

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/ulikunitz/xz"
	"github.com/ulikunitz/xz/lzma"
)

// CompressionFormat selects the codec wrapped around the backup tar stream.
type CompressionFormat string

const (
	Gzip CompressionFormat = "gzip"
	XZ   CompressionFormat = "xz"
)

// Extension returns the standard archive suffix, or empty for invalid formats.
func (format CompressionFormat) Extension() string {
	switch format {
	case "", Gzip:
		return ".tar.gz"
	case XZ:
		return ".tar.xz"
	default:
		return ""
	}
}

// CompressionLevel selects a per-codec trade-off, not a numeric xz(1) preset.
type CompressionLevel string

const (
	CompressionFast     CompressionLevel = "fast"
	CompressionBalanced CompressionLevel = "balanced"
	CompressionMaximum  CompressionLevel = "maximum"
)

func archiveCompression(path string, format CompressionFormat, level CompressionLevel) (CompressionFormat, CompressionLevel, error) {
	name := strings.ToLower(path)
	var fromSuffix CompressionFormat
	switch {
	case strings.HasSuffix(name, XZ.Extension()):
		fromSuffix = XZ
	case strings.HasSuffix(name, Gzip.Extension()):
		fromSuffix = Gzip
	}
	if format == "" {
		format = fromSuffix
		if format == "" {
			// Existing backup commands can use an arbitrary filename.
			format = Gzip
		}
	} else if format.Extension() == "" {
		return "", "", errors.New("backup: compression format must be gzip or xz")
	} else if fromSuffix != "" && fromSuffix != format {
		return "", "", errors.New("backup: compression format does not match the archive extension")
	}
	switch level {
	case "":
		level = CompressionBalanced
	case CompressionFast, CompressionBalanced, CompressionMaximum:
	default:
		return "", "", errors.New("backup: compression level must be fast, balanced, or maximum")
	}
	return format, level, nil
}

func compressionWriter(output io.Writer, format CompressionFormat, level CompressionLevel) (io.WriteCloser, error) {
	switch format {
	case Gzip:
		value := gzip.DefaultCompression
		switch level {
		case CompressionFast:
			value = gzip.BestSpeed
		case CompressionMaximum:
			value = gzip.BestCompression
		}
		return gzip.NewWriterLevel(output, value)
	case XZ:
		cfg := xz.WriterConfig{DictCap: 2 << 20, Matcher: lzma.HashTable4}
		switch level {
		case CompressionFast:
			cfg.DictCap = 256 << 10
		case CompressionMaximum:
			// Keep the bounded hash matcher: the alternative unbalanced
			// tree degenerates on real, often zero-filled SQLite pages.
			cfg.DictCap = 8 << 20
		}
		return cfg.NewWriter(output)
	default:
		return nil, errors.New("backup: unsupported compression format")
	}
}

var gzipMagic = []byte{0x1f, 0x8b}
var xzMagic = []byte{0xfd, '7', 'z', 'X', 'Z', 0x00}

func compressionReader(input io.Reader) (io.ReadCloser, error) {
	buf := bufio.NewReader(input)
	header, err := buf.Peek(len(xzMagic))
	if err != nil {
		return nil, err
	}
	switch {
	case bytes.HasPrefix(header, gzipMagic):
		return gzip.NewReader(buf)
	case bytes.Equal(header, xzMagic):
		// Cap attacker-declared dictionary allocation before decoding.
		decoded, err := (xz.ReaderConfig{DictCap: 64 << 20}).NewReader(buf)
		if err != nil {
			return nil, err
		}
		return io.NopCloser(decoded), nil
	default:
		return nil, errors.New("expected a gzip or xz compressed tar archive")
	}
}

// tar.Reader finishes at the tar end markers, which occur before the outer
// codec footer. Drain the stream to force checksum, length and trailer checks.
// Standard tar writers may include more zero padding after the end markers;
// bound that padding and reject hidden nonzero payloads.
func finishCompressedArchive(r io.Reader) error {
	const maxPadding = 1 << 20
	var buffer [4096]byte
	total := 0
	for {
		n, err := r.Read(buffer[:])
		total += n
		if total > maxPadding {
			return errors.New("backup: excessive padding after the tar archive")
		}
		for _, v := range buffer[:n] {
			if v != 0 {
				return errors.New("backup: unexpected data after the tar archive")
			}
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("backup: verify compression trailer: %w", err)
		}
	}
}
