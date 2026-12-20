package loreserver

import (
	"context"
	"errors"
	"os"
	"reflect"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/nativepush"
	"github.com/pelletier/go-toml/v2"
)

func TestNativePushRendersOnlyFixedPostCommand(t *testing.T) {
	r, err := nativepush.Listen(t.Context(), func(context.Context, string, string) {})
	if errors.Is(err, nativepush.ErrUnsupported) {
		t.Skip("private native hook FIFO unavailable on this OS")
	}
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	c := Config{}
	if err = c.EnableNativePush(r); err != nil {
		t.Fatal(err)
	}
	var out struct {
		Hooks struct {
			Command struct {
				Enabled       bool
				MaxConcurrent int `toml:"max_concurrent"`
				Run           []struct {
					HookPoints       []string `toml:"hook_points"`
					Handler, Program string
					Args             []string
					Timeout          int `toml:"timeout_ms"`
				}
			}
		}
	}
	if err = toml.Unmarshal([]byte(renderConfig(c)), &out); err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	h := out.Hooks.Command
	if !h.Enabled || h.MaxConcurrent != 4 || len(h.Run) != 1 {
		t.Fatalf("unexpected command hook configuration: %+v", h)
	}
	run := h.Run[0]
	if run.Program != exe || run.Handler != "post" || !reflect.DeepEqual(run.HookPoints, []string{"BranchPush"}) || run.Timeout != 1500 || !reflect.DeepEqual(run.Args, []string{nativepush.Command, r.Path, "{repository}", "{branch}"}) {
		t.Fatalf("unexpected hook command: %+v", run)
	}
}
