// Package processlease propagates an already locked local resource descriptor
// to cooperating subprocesses, so an orphaned child still pins its scratch.
package processlease

import (
	"context"
	"os"
	"os/exec"
)

type fileContextKey struct{}

func WithFile(ctx context.Context, file *os.File) context.Context {
	return context.WithValue(ctx, fileContextKey{}, file)
}

// Attach must run before Start. It never passes paths or credentials from
// the environment. The caller owns the descriptor and may close it only
// after the child has started; the child inherits the same open description.
func Attach(ctx context.Context, command *exec.Cmd) {
	if file, ok := ctx.Value(fileContextKey{}).(*os.File); ok && file != nil {
		command.ExtraFiles = append(command.ExtraFiles, file)
	}
}
