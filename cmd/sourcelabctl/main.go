// Command sourcelabctl performs local maintenance and scoped SourceLab API tasks.
package main

import (
	"context"
	"os"

	"github.com/Open-VCS/SourceLab/internal/operatorcli"
)

func main() {
	if status := operatorcli.Run(context.Background(), os.Args[1:], os.Stdin, os.Stdout, os.Stderr); status != 0 {
		os.Exit(status)
	}
}
