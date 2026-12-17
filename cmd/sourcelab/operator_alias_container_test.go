//go:build sourcelab_container

package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func TestContainerOperatorAliasUsesExactProgramName(t *testing.T) {
	for _, args := range [][]string{nil, {"sourcelab", "sourcelabctl", "help"}, {"/usr/local/bin/other", "help"}} {
		if _, matched := runOperatorAlias(args, nil, nil, nil); matched {
			t.Fatalf("unexpected operator CLI dispatch for %q", args)
		}
	}
	for _, tc := range []struct {
		name   string
		args   []string
		status int
	}{
		{"link in PATH", []string{"sourcelabctl", "help"}, 0},
		{"absolute link path", []string{"/usr/local/bin/sourcelabctl", "--help"}, 0},
		{"usage through link", []string{"sourcelabctl"}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			got, matched := runOperatorAlias(tc.args, os.Stdin, &stdout, &stderr)
			if !matched || got != tc.status {
				t.Fatalf("dispatch(%q) = %d, %t; want %d, true", tc.args, got, matched, tc.status)
			}
			if got == 0 && (!strings.Contains(stdout.String(), "sourcelabctl passwd") || stderr.Len() != 0) ||
				got == 2 && (!strings.Contains(stderr.String(), "sourcelabctl passwd") || stdout.Len() != 0) {
				t.Fatal("operator command lost its original help and usage streams")
			}
		})
	}
}
