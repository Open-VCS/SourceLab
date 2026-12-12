package instanceconfig

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestSnapshotDownloadSettings(t *testing.T) {
	env := func(key string) (string, bool) {
		if key == "VERSIONLAB_SNAPSHOT_MAX_BYTES" {
			return "68719476736", true
		}
		return "", false
	}
	m, err := Open(filepath.Join(t.TempDir(), "versionlab.toml"), Options{Getenv: env})
	if err != nil {
		t.Fatal(err)
	}
	_, err = m.Update(m.Snapshot().Revision, map[string]json.RawMessage{
		SnapshotMaxPathsKey: json.RawMessage("262144"),
		SnapshotTimeoutKey:  json.RawMessage("3600"),
	})
	if err != nil {
		t.Fatal(err)
	}
	got := m.SnapshotDownloads()
	if want := (SnapshotDownloadPolicy{64 << 30, 256 << 10, time.Hour}); got != want {
		t.Fatalf("settings not active: got %+v want %+v", got, want)
	}
	for key, invalid := range map[string]string{
		SnapshotMaxPathsKey: "262145",
		SnapshotTimeoutKey:  "3601",
	} {
		_, err := m.Update(m.Snapshot().Revision, map[string]json.RawMessage{key: json.RawMessage(invalid)})
		if !errors.Is(err, ErrInvalid) || m.SnapshotDownloads() != got {
			t.Fatalf("invalid setting %s accepted or changed active limits: %v", key, err)
		}
	}
}
