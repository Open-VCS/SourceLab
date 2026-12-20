package loreserver

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Open-VCS/SourceLab/internal/nativepush"
)

// EnableNativePush installs only the fixed local post-push notifier. Private
// fields deliberately do not expose a command, script, hook phase, or argument
// list to the config file/environment. Only the supervisor may select the
// FIFO created by its own nativepush.Receiver.
func (c *Config) EnableNativePush(receiver *nativepush.Receiver) error {
	program, err := os.Executable()
	if err != nil || !filepath.IsAbs(program) || strings.ContainsAny(program, "{}") ||
		receiver == nil || !filepath.IsAbs(receiver.Path) || strings.ContainsAny(receiver.Path, "{}") {
		return errors.New("native push helper unavailable")
	}
	c.nativePushProgram, c.nativePushPath = program, receiver.Path
	return nil
}

func renderNativePush(b *strings.Builder, cfg Config) {
	if cfg.nativePushPath == "" {
		return
	}
	// Never use {revision}: a push's requested revision need not be the
	// resulting remote tip. Consumers query their existing authority.
	fmt.Fprintf(b, "\n[hooks.command]\nenabled = true\nmax_concurrent = 4\n\n[[hooks.command.run]]\nhook_points = [\"BranchPush\"]\nhandler = \"post\"\nprogram = %s\nargs = %s\ntimeout_ms = 1500\n", tomlString(cfg.nativePushProgram), tomlStringArray([]string{nativepush.Command, cfg.nativePushPath, "{repository}", "{branch}"}))
}
