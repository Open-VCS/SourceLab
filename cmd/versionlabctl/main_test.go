package main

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
		if !strings.Contains(stdout.String(), "versionlabctl passwd") {
			t.Errorf("run(%q) output missing usage: %q", args, stdout.String())
		}
	}
}
