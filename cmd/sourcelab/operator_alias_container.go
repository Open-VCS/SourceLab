//go:build sourcelab_container

package main

import (
	"context"
	"io"
	"os"
	"path/filepath"

	"github.com/Open-VCS/SourceLab/internal/operatorcli"
)

// The image links sourcelabctl to this executable. Match its program name,
// not a server argument, and dispatch before starting any server work.
func runOperatorAlias(args []string, stdin *os.File, stdout, stderr io.Writer) (int, bool) {
	if len(args) == 0 || filepath.Base(args[0]) != "sourcelabctl" {
		return 0, false
	}
	return operatorcli.Run(context.Background(), args[1:], stdin, stdout, stderr), true
}
