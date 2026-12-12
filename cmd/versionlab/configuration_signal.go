//go:build unix

package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/Open-VCS/VersionLab/internal/instanceconfig"
)

func listenConfigurationReload(ctx context.Context, manager *instanceconfig.Manager, stderr io.Writer) func() {
	if manager == nil {
		return func() {}
	}
	ctx, cancel := context.WithCancel(ctx)
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGHUP)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-ctx.Done():
				return
			case <-ch:
				if _, err := manager.Reload(); err != nil {
					fmt.Fprintln(stderr, "versionlab: configuration reload rejected:", err)
				} else {
					fmt.Fprintln(stderr, "versionlab: configuration reloaded; restart-only settings apply on restart")
				}
			}
		}
	}()
	return func() {
		signal.Stop(ch)
		cancel()
		<-done
	}
}
