package backup

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ulikunitz/xz"
)

func TestArchiveCompressionSelection(t *testing.T) {
	for _, tc := range []struct {
		path       string
		format     CompressionFormat
		level      CompressionLevel
		wantFormat CompressionFormat
		wantLevel  CompressionLevel
	}{
		{"legacy", "", "", Gzip, CompressionBalanced},
		{"archive.TAR.XZ", "", CompressionFast, XZ, CompressionFast},
		{"archive.tar.gz", Gzip, CompressionMaximum, Gzip, CompressionMaximum},
	} {
		gotFormat, gotLevel, err := archiveCompression(tc.path, tc.format, tc.level)
		if err != nil || gotFormat != tc.wantFormat || gotLevel != tc.wantLevel {
			t.Fatalf("archiveCompression(%+v) = %s, %s, %v", tc, gotFormat, gotLevel, err)
		}
	}
	for _, tc := range []CreateOptions{
		{OutputPath: "unused.tar.gz", CompressionFormat: XZ},
		{OutputPath: "unused.tar.xz", CompressionFormat: "zip"},
		{OutputPath: "unused.tar.xz", CompressionLevel: "arbitrary"},
	} {
		if _, err := Create(context.Background(), tc); err == nil || !strings.Contains(err.Error(), "compression") {
			t.Fatalf("invalid request %+v accepted: %v", tc, err)
		}
	}
}

func TestCompressionPresetsAndBoundedDictionary(t *testing.T) {
	payload := bytes.Repeat([]byte("data that has the same content repeatedly.\n"), 2048)
	for _, format := range []CompressionFormat{Gzip, XZ} {
		var streams [3][]byte
		for i, level := range []CompressionLevel{CompressionFast, CompressionBalanced, CompressionMaximum} {
			var buf bytes.Buffer
			w, err := compressionWriter(&buf, format, level)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := w.Write(payload); err != nil {
				t.Fatal(err)
			}
			if err := w.Close(); err != nil {
				t.Fatal(err)
			}
			streams[i] = buf.Bytes()
			r, err := compressionReader(&buf)
			if err != nil {
				t.Fatal(err)
			}
			got, err := io.ReadAll(r)
			r.Close()
			if err != nil || !bytes.Equal(got, payload) {
				t.Fatalf("%s/%s: bad round trip: %v", format, level, err)
			}
		}
		if bytes.Equal(streams[0], streams[1]) || bytes.Equal(streams[0], streams[2]) {
			t.Fatalf("%s speed preset had no effect", format)
		}
	}

	// Change the declared LZMA2 dictionary in a legitimate small stream and
	// recompute the short block-header CRC. The decoder must reject it
	// without ever allocating the forged dictionary.
	var buf bytes.Buffer
	w, err := (xz.WriterConfig{DictCap: 1 << 20}).NewWriter(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("small")); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	stream := buf.Bytes()
	const blockHeader = 12
	chunk := stream[blockHeader : blockHeader+(int(stream[blockHeader])+1)*4]
	// Writer emits one LZMA2 filter with a single property byte.
	if chunk[1] != 0 || chunk[2] != 0x21 || chunk[3] != 1 {
		t.Fatalf("unexpected xz block header: %x", chunk)
	}
	chunk[4] = 40 // 4 GiB - 1 dictionary
	binary.LittleEndian.PutUint32(chunk[len(chunk)-4:], crc32.ChecksumIEEE(chunk[:len(chunk)-4]))
	r, err := compressionReader(bytes.NewReader(stream))
	if err != nil {
		t.Fatal(err)
	}
	_, err = io.ReadAll(r)
	r.Close()
	if err == nil || !strings.Contains(err.Error(), "dictionary") {
		t.Fatalf("forged oversized XZ dictionary was not rejected: %v", err)
	}
}

func TestVerifyAndRestoreCheckCompressionTrailer(t *testing.T) {
	for _, format := range []CompressionFormat{Gzip, XZ} {
		t.Run(string(format), func(t *testing.T) {
			s := scheduleFixture(t)
			for _, root := range s.CreateOptions.Roots {
				if err := os.WriteFile(filepath.Join(root.Path, "data.txt"), []byte(root.Kind), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			ctx := context.Background()
			opts := s.CreateOptions
			opts.Scope = ScopeFull
			opts.CompressionFormat = format
			opts.OutputPath = filepath.Join(s.Policy.StorageRoot, "backup"+format.Extension())
			if _, err := Create(ctx, opts); err != nil {
				t.Fatal(err)
			}
			actual, err := os.ReadFile(opts.OutputPath)
			if err != nil {
				t.Fatal(err)
			}
			wantMagic := gzipMagic
			damage := len(actual) - 8 // gzip payload CRC
			if format == XZ {
				wantMagic = xzMagic
				damage = len(actual) - 12
			} // XZ footer CRC
			if !bytes.HasPrefix(actual, wantMagic) {
				t.Fatalf("wrong %s archive magic", format)
			}
			renamed := filepath.Join(t.TempDir(), "no-codec-suffix")
			if err := os.Rename(opts.OutputPath, renamed); err != nil {
				t.Fatal(err)
			}
			if _, err := Verify(ctx, renamed); err != nil {
				t.Fatalf("magic detection failed: %v", err)
			}
			dir := t.TempDir()
			restore := RestoreOptions{ArchivePath: renamed, DatabaseURL: "sqlite://" + filepath.Join(dir, "clean.db"),
				Roots: []Root{{RootKindRepositories, filepath.Join(dir, "repos")}, {RootKindLoreData, filepath.Join(dir, "lore")}}, Confirm: true}
			for label, corrupt := range map[string][]byte{"truncated": actual[:len(actual)-1], "footer_crc": bytes.Clone(actual)} {
				if label == "footer_crc" {
					corrupt[damage] ^= 0xff
				}
				corruptPath := filepath.Join(dir, fmt.Sprintf("%s-bad", label))
				if err := os.WriteFile(corruptPath, corrupt, 0o600); err != nil {
					t.Fatal(err)
				}
				if _, err := Verify(ctx, corruptPath); err == nil {
					t.Fatalf("%s compression damage accepted", label)
				}
				restore.ArchivePath = corruptPath
				if _, err := Restore(ctx, restore); err == nil {
					t.Fatalf("restored %s archive", label)
				}
				if _, err := os.Stat(filepath.Join(dir, "clean.db")); !os.IsNotExist(err) {
					t.Fatalf("damaged archive wrote restore state: %v", err)
				}
			}
			restore.ArchivePath = renamed
			if _, err := Restore(ctx, restore); err != nil {
				t.Fatal(err)
			}
			assertBackupDB(t, filepath.Join(dir, "clean.db"), "first")
			for _, root := range restore.Roots {
				got, err := os.ReadFile(filepath.Join(root.Path, "data.txt"))
				if err != nil || string(got) != root.Kind {
					t.Fatalf("restored %s = %q, %v", root.Kind, got, err)
				}
			}
		})
	}
}

func TestCompressionRejectsTrailingTarPayload(t *testing.T) {
	for _, format := range []CompressionFormat{Gzip, XZ} {
		var buf bytes.Buffer
		w, err := compressionWriter(&buf, format, CompressionFast)
		if err != nil {
			t.Fatal(err)
		}
		tarW := tar.NewWriter(w)
		if err := tarW.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, "unexpected"); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		r, err := compressionReader(&buf)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tar.NewReader(r).Next(); err != io.EOF {
			t.Fatal(err)
		}
		if err := finishCompressedArchive(r); err == nil {
			t.Fatal("accepted unpacked payload after the end marker")
		}
		r.Close()
	}
}
