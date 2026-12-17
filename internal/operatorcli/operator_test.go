package operatorcli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"testing"
)

func TestRunRejectsInvalidInvocations(t *testing.T) {
	for _, args := range [][]string{
		nil,
		{"unknown"},
		{"passwd"},
		{"passwd", "alice", "extra"},
		{"passwd", ""},
		{"passwd", "--password"},
	} {
		var stdout, stderr bytes.Buffer
		err := run(context.Background(), args, os.Stdin, &stdout, &stderr)
		if !errors.Is(err, errUsage) {
			t.Errorf("run(%q) error = %v, want %v", args, err, errUsage)
		}
	}
}

func TestRunHelp(t *testing.T) {
	for _, args := range [][]string{
		{"help"},
		{"-h"},
		{"--help"},
		{"passwd", "--help"},
	} {
		var stdout, stderr bytes.Buffer
		if err := run(context.Background(), args, os.Stdin, &stdout, &stderr); err != nil {
			t.Errorf("run(%q): %v", args, err)
		}
		if !strings.Contains(stdout.String(), "sourcelabctl passwd") {
			t.Errorf("run(%q) output missing usage: %q", args, stdout.String())
		}
	}
}

func TestRunPreservesTerminalAndExitStatus(t *testing.T) {
	stdin, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer stdin.Close()
	defer writer.Close()

	for _, tc := range []struct {
		name    string
		args    []string
		status  int
		snippet string
	}{
		{"help", []string{"--help"}, 0, "sourcelabctl passwd"},
		{"usage", []string{"unknown"}, 2, "sourcelabctl passwd"},
		{"password must be read from a terminal", []string{"passwd", "alice"}, 1, "sourcelabctl: standard input is not a terminal"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if got := Run(t.Context(), tc.args, stdin, &stdout, &stderr); got != tc.status {
				t.Fatalf("status = %d, want %d", got, tc.status)
			}
			if tc.status == 0 && (!strings.Contains(stdout.String(), tc.snippet) || stderr.Len() != 0) {
				t.Fatalf("wrong help streams: %q, %q", &stdout, &stderr)
			}
			if tc.status != 0 && (!strings.Contains(stderr.String(), tc.snippet) || stdout.Len() != 0) {
				t.Fatalf("wrong error streams: %q, %q", &stdout, &stderr)
			}
		})
	}
}
