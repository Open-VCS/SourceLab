//go:build !sourcelab_container

package main

import (
	"io"
	"os"
)

func runOperatorAlias([]string, *os.File, io.Writer, io.Writer) (int, bool) {
	return 0, false
}
