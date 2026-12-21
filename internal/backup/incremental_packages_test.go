package backup

import (
	"archive/tar"
	"bytes"
	"path"
	"path/filepath"
	"strings"
	"testing"
)

func TestFilesystemPackagesDatabaseScopeIncrementalRejectedBeforeRestic(t *testing.T) {
	cfg := CreateOptions{PackageRoot: filepath.Join(t.TempDir(), "package-store")}
	commands := &fakeRunner{tools: map[string]string{"restic": "restic"}}
	cfg.Runner = commands
	s := Schedule{CreateOptions: cfg}
	if _, err := s.incremental(t.Context(), ScopeDatabase, t.TempDir()); err == nil || !strings.Contains(err.Error(), "full-scope") || len(commands.calls) != 0 {
		t.Fatalf("unexpected incremental database-only result: %v, %+v", err, commands.calls)
	}
}

func TestFilesystemPackagesIncrementalReadbackRejectsOmissionsAndUnexpectedFiles(t *testing.T) {
	m := incrementalSnapshot{StageRoot: "/fixture/snapshot.restic-stage", DatabaseFile: "db", DatabaseSHA256: HashBytes([]byte("db")), DatabaseBytes: 2, PackageObjectsRoot: "/fixture/packages/objects", PackageObjects: []PackageObject{{ID: "object", Size: 1, SHA256: HashBytes([]byte("x"))}}}
	for _, name := range []string{"good", "missing", "wrong", "unexpected", "duplicate"} {
		t.Run(name, func(t *testing.T) {
			var out bytes.Buffer
			w := tar.NewWriter(&out)
			add := func(p, data string) {
				t.Helper()
				if err := w.WriteHeader(&tar.Header{Name: strings.TrimPrefix(p, "/"), Typeflag: tar.TypeReg, Size: int64(len(data)), Mode: 0600}); err != nil {
					t.Fatal(err)
				}
				if _, err := w.Write([]byte(data)); err != nil {
					t.Fatal(err)
				}
			}
			add(path.Join(m.StageRoot, m.DatabaseFile), "db")
			add(path.Join(m.StageRoot, stageMarker), "")
			add(path.Join(m.StageRoot, "manifest.json"), "manifest")
			if name != "missing" {
				body := "x"
				if name == "wrong" {
					body = "z"
				}
				add(path.Join(m.PackageObjectsRoot, "object"), body)
			}
			if name == "unexpected" {
				add(path.Join(m.PackageObjectsRoot, "other"), "x")
			}
			if name == "duplicate" {
				add(path.Join(m.PackageObjectsRoot, "object"), "x")
			}
			if err := w.Close(); err != nil {
				t.Fatal(err)
			}
			err := verifyIncrementalPackageTar(&out, m, []byte("manifest"))
			if (name == "good") != (err == nil) {
				t.Fatalf("unexpected read-back result: %v", err)
			}
		})
	}
}

func TestIncrementalArchiveCanonicalPaths(t *testing.T) {
	for _, tc := range []struct {
		path  string
		valid bool
	}{
		{"/fixture/packages/objects", true},
		{"fixture/packages/objects", false},
		{"/", false},
		{"/fixture/packages/./objects", false},
		{"/fixture/packages/objects/", false},
		{"/fixture/packages\\objects", false},
	} {
		t.Run(tc.path, func(t *testing.T) {
			if got := validIncrementalArchivePath(tc.path); got != tc.valid {
				t.Fatalf("validIncrementalArchivePath(%q) = %t, want %t", tc.path, got, tc.valid)
			}
		})
	}
}
