package backup

import (
	"strings"
	"testing"
	"time"
)

func validManifest() *Manifest {
	return &Manifest{
		FormatVersion:     FormatVersion,
		CreatedAt:         time.Date(2026, 12, 6, 2, 0, 0, 0, time.UTC),
		VersionLabVersion: "0.1.0",
		LoreVersion:       "0.15.0",
		Database: DatabaseManifest{
			Backend: BackendSQLite,
			Method:  "sqlite-vacuum-into",
			Path:    "database/versionlab.db",
		},
		Roots: []RootManifest{
			{Kind: RootKindRepositories, Path: ArchiveRepositories, Files: 1, Bytes: 5},
			{Kind: RootKindLoreData, Path: ArchiveLoreData},
		},
		Entries: []EntryManifest{
			{Path: "database/versionlab.db", Type: EntryFile, Size: 5, Mode: 0o600, SHA256: HashBytes([]byte("hello"))},
			{Path: "repositories/README.md", Type: EntryFile, Size: 5, Mode: 0o644, SHA256: HashBytes([]byte("hello"))},
			{Path: "repositories/project", Type: EntryDir, Mode: 0o755},
		},
	}
}

func TestManifestValidate(t *testing.T) {
	if err := validManifest().Validate(); err != nil {
		t.Fatalf("valid manifest rejected: %v", err)
	}
}

func TestManifestValidateRejectsUnsupportedFormat(t *testing.T) {
	m := validManifest()
	m.FormatVersion = FormatVersion + 1
	if err := m.Validate(); err == nil || !strings.Contains(err.Error(), "format version") {
		t.Fatalf("error = %v, want format version error", err)
	}
}

func TestManifestValidateRequiresVersions(t *testing.T) {
	for name, mutate := range map[string]func(*Manifest){
		"missing versionlab version": func(m *Manifest) { m.VersionLabVersion = " " },
		"missing lore version":       func(m *Manifest) { m.LoreVersion = "" },
		"missing timestamp":          func(m *Manifest) { m.CreatedAt = time.Time{} },
		"missing backend":            func(m *Manifest) { m.Database.Backend = "oracle" },
		"missing database entry": func(m *Manifest) {
			m.Entries = m.Entries[1:]
		},
		"database entry is a directory": func(m *Manifest) {
			m.Entries[0].Type = EntryDir
			m.Entries[0].SHA256 = ""
			m.Entries[0].Size = 0
		},
		"duplicate entry": func(m *Manifest) {
			m.Entries = append(m.Entries, m.Entries[1])
		},
		"entry outside declared roots": func(m *Manifest) {
			m.Entries = append(m.Entries, EntryManifest{Path: "elsewhere/x", Type: EntryDir})
		},
		"bad checksum": func(m *Manifest) { m.Entries[1].SHA256 = "abc" },
		"unsafe path": func(m *Manifest) {
			m.Entries[1].Path = "../repositories/README.md"
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := validManifest()
			mutate(m)
			if err := m.Validate(); err == nil {
				t.Fatal("manifest accepted, want error")
			}
		})
	}
}
