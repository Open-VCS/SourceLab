package lore

import (
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestManagedWorkspaceRemoteUpdatesOnlyVerifiedLegacyEndpoint(t *testing.T) {
	const storage = "12345678-1234-1234-1234-123456789012"
	const id = "0123456789abcdef0011223344556677"
	const target = "lores://native.example.test:41337"
	const original = "# Stock Lore settings\r\nremote_url = 'lores://127.0.0.1:41338' # former socket\r\n[other]\r\nremote_url = 'lore://another.example.test:41337'\r\n"
	for _, tc := range []struct {
		name, data, id string
		symlink        bool
		wantError      bool
	}{
		{name: "legacy loopback", data: original, id: id},
		{name: "legacy plaintext", data: strings.Replace(original, "lores://127.0.0.1:41338", "lore://localhost:41337", 1), id: id},
		{name: "legacy IPv6", data: strings.Replace(original, "lores://127.0.0.1:41338", "lores://[::1]:41337", 1), id: id},
		{name: "unrelated origin", data: strings.Replace(original, "127.0.0.1", "unrelated.example.test", 1), id: id, wantError: true},
		{name: "wrong repository", data: original, id: strings.Repeat("0", 32), wantError: true},
		{name: "symlink metadata", data: original, id: id, symlink: true, wantError: true},
		{name: "invalid TOML", data: original + "[oops", id: id, wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			meta := filepath.Join(root, storage, ".lore")
			if err := os.MkdirAll(meta, 0700); err != nil {
				t.Fatal(err)
			}
			diskID, err := hex.DecodeString(tc.id)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(meta, "id"), diskID, 0600); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(meta, "config.toml")
			final := path
			if tc.symlink {
				final = filepath.Join(t.TempDir(), "untouched.toml")
				if err := os.Symlink(final, path); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(final, []byte(tc.data), 0640); err != nil {
				t.Fatal(err)
			}
			migration := NewManagedWorkspaceRemote(root, target)
			var group sync.WaitGroup
			for range 8 {
				group.Go(func() {
					if err := migration.Ensure(storage, id); (err != nil) != tc.wantError {
						t.Errorf("Ensure returned %v", err)
					}
				})
			}
			group.Wait()
			got, err := os.ReadFile(final)
			if err != nil {
				t.Fatal(err)
			}
			want := tc.data
			if !tc.wantError {
				from := strings.Index(want, "'")
				end := from + 1 + strings.Index(want[from+1:], "'")
				want = want[:from] + "\"" + target + "\"" + want[end+1:]
			}
			if string(got) != want {
				t.Fatalf("unexpected TOML change:\n%s\nwant:\n%s", got, want)
			}
			info, err := os.Stat(final)
			if err != nil || info.Mode().Perm() != 0640 {
				t.Fatal("file mode was changed")
			}
		})
	}
}
