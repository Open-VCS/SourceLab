package instanceconfig

const (
	DiffMaxPatchBytesKey = "repositories.diff_max_patch_bytes"
	DiffMaxFilesKey      = "repositories.diff_max_files"
	DiffMaxLinesKey      = "repositories.diff_max_lines"

	// MaxDiffDisplayLimit matches the hard native JSON byte ceiling: no
	// accepted output can contain more patch bytes, lines, or file events.
	MaxDiffDisplayLimit = 16 << 20
)

type DiffDisplayLimits struct {
	PatchBytes int
	Files      int
	Lines      int
}

// DiffDisplayLimits reads one immutable configuration snapshot per request.
func (m *Manager) DiffDisplayLimits() DiffDisplayLimits {
	if m != nil {
		if snapshot := m.live.Load(); snapshot != nil {
			read := func(key string) int {
				number, _ := (*snapshot)[key].(int64)
				return int(number)
			}
			return DiffDisplayLimits{
				PatchBytes: read(DiffMaxPatchBytesKey),
				Files:      read(DiffMaxFilesKey),
				Lines:      read(DiffMaxLinesKey),
			}
		}
	}
	return DiffDisplayLimits{}
}
