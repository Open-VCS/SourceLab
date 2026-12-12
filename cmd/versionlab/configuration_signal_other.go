//go:build !unix

package main

import (
	"context"
	"io"

	"github.com/Open-VCS/VersionLab/internal/instanceconfig"
)

func listenConfigurationReload(context.Context, *instanceconfig.Manager, io.Writer) func() {
	return func() {}
}
