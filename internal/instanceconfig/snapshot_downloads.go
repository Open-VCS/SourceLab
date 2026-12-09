package instanceconfig

import "time"

const (
	SnapshotMaxBytesKey = "repositories.snapshot_max_bytes"
	SnapshotMaxPathsKey = "repositories.snapshot_max_paths"
	SnapshotTimeoutKey  = "repositories.snapshot_timeout_seconds"

	DefaultSnapshotMaxBytes = int64(4 << 30)
	DefaultSnapshotMaxPaths = int64(32 << 10)
	DefaultSnapshotTimeout  = int64(600)
)

// SnapshotDownloadPolicy is copied at the start of each branch or release ZIP
// request so an in-progress request cannot see half of a settings update.
type SnapshotDownloadPolicy struct {
	MaxBytes           uint64
	MaxPaths           int
	PreparationTimeout time.Duration
}

func (m *Manager) SnapshotDownloads() SnapshotDownloadPolicy {
	p := SnapshotDownloadPolicy{uint64(DefaultSnapshotMaxBytes), int(DefaultSnapshotMaxPaths), time.Duration(DefaultSnapshotTimeout) * time.Second}
	if m == nil {
		return p
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if v, ok := m.running[SnapshotMaxBytesKey].(int64); ok {
		p.MaxBytes = uint64(v)
	}
	if v, ok := m.running[SnapshotMaxPathsKey].(int64); ok {
		p.MaxPaths = int(v)
	}
	if v, ok := m.running[SnapshotTimeoutKey].(int64); ok {
		p.PreparationTimeout = time.Duration(v) * time.Second
	}
	return p
}
