package repoapi

import (
	"context"
	"errors"
)

const (
	maxWebStagePaths     = 512
	maxWebStagePathBytes = 24 * 1024
)

// stageWebCommitPaths batches the validated path arguments without scanning the
// workspace. A scan would also stage other edits in the same folders. Keep
// batches small enough to bound argv (including each terminating NUL) and the
// amount of native output captured by a single call.
func (s *Server) stageWebCommitPaths(ctx context.Context, workspace string, files []string) error {
	for len(files) != 0 {
		n, size := 0, 0
		for n < len(files) && n < maxWebStagePaths {
			size += len(files[n]) + 1
			if size > maxWebStagePathBytes {
				break
			}
			n++
		}
		if n == 0 {
			return errors.New("web commit path exceeds native argument budget")
		}
		args := make([]string, 0, n+2)
		args = append(args, "stage", "--")
		args = append(args, files[:n]...)
		if _, err := s.runLore(ctx, workspace, true, args...); err != nil {
			return err
		}
		files = files[n:]
	}
	return nil
}
