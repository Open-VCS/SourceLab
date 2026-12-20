package mirrorbridge

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStageCompletionExposesOnlyNumericNativeCode(t *testing.T) {
	private := "user-specific path and credential"
	failing := []event{
		{Tag: "log", Data: []byte(`{"message":"discarded"}`)},
		{Tag: "complete", Data: []byte(`{"status":1,"error":{"errorCode":197,"message":"` + private + `"}}`)},
	}
	for _, underlying := range []error{nil, context.DeadlineExceeded} {
		result := stageCompletionError(failing, underlying)
		if result == nil || StageDiagnostic(result).Code != 197 || strings.Contains(result.Error(), private) {
			t.Fatalf("unsafe or missing staging error: %v", result)
		}
		if underlying != nil && !errors.Is(result, underlying) {
			t.Fatal("lost underlying error")
		}
	}
	for _, eventData := range []string{
		`{"status":0,"error":{"errorCode":197}}`,
		`{"error":{"errorCode":197}}`,
		`{"status":2,"error":{"errorCode":9000000000}}`,
		`{"status":2,"error":{"errorCode":"path that is not a number"}}`,
	} {
		run := []event{{Tag: "complete", Data: []byte(eventData)}}
		if code := StageDiagnostic(stageCompletionError(run, nil)).Code; code != 0 {
			t.Fatalf("non-error or invalid completion published a code: %d", code)
		}
	}
}

func TestOfficialLoreStageErrorUsesSafeCaseCategory(t *testing.T) {
	bin := os.Getenv("SOURCELAB_TEST_LORE")
	if bin == "" {
		t.Skip("stock Lore binary not supplied")
	}
	home, checkout := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	ctx := t.Context()
	if _, err := lore(ctx, bin, checkout, "repository", "create", "stage-case-diagnostic"); err != nil {
		t.Fatal(err)
	}
	const privateFixture = "CaseOnlyFixture"
	first, second := filepath.Join(checkout, privateFixture), filepath.Join(checkout, strings.ToLower(privateFixture))
	if err := os.WriteFile(first, []byte("one"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(second); !errors.Is(err, os.ErrNotExist) {
		t.Skip("fixture requires a case-sensitive filesystem")
	}
	if err := os.WriteFile(second, []byte("different"), 0o600); err != nil {
		t.Fatal(err)
	}
	events, err := loreCLI(ctx, bin, checkout, nil, true, "stage", "--force", "--case", "rename", ".")
	result := stageCompletionError(events, err)
	detail := StageDiagnostic(result)
	if result == nil || detail.Code == 0 || !detail.CaseRename || strings.Contains(result.Error(), privateFixture) ||
		strings.Contains(result.Error(), checkout) {
		t.Fatalf("native stage error did not produce a safe case diagnostic: %+v, %v", detail, result)
	}
}
