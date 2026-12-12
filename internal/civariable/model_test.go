package civariable

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestVaultAuthenticatesIdentityAndNeverReturnsHiddenValue(t *testing.T) {
	const marker = "disposable-sensitive-fixture"
	d := Definition{Key: "DEPLOY_VALUE", Kind: KindFile, Visibility: Hidden, Protected: true, Description: "Deploy value", Value: marker}
	vault := NewVault([]byte("fixture-key-material"))
	record, err := vault.Seal("repo-A", d)
	if err != nil {
		t.Fatal(err)
	}
	if record.Ciphertext == "" || strings.Contains(record.Ciphertext, marker) {
		t.Fatal("persistent value was not encrypted")
	}
	resaved, err := vault.Seal("repo-A", d)
	if err != nil || resaved.Ciphertext == record.Ciphertext {
		t.Fatal("sealing did not use a fresh nonce")
	}
	opened, err := vault.Open(record)
	if err != nil || opened != d {
		t.Fatal("could not recover encrypted definition")
	}
	for _, view := range []any{record, AdminView(opened)} {
		response, err := json.Marshal(view)
		if err != nil || strings.Contains(string(response), marker) || strings.Contains(string(response), `"value"`) {
			t.Fatal("persistent or admin view leaked a hidden value")
		}
	}
	for _, alter := range []func(*Record){
		func(row *Record) { row.RepositoryID = "repo-B" },
		func(row *Record) { row.Name = "OTHER" },
		func(row *Record) { row.Protected = false },
		func(row *Record) { row.Visibility = Visible },
		func(row *Record) { row.Kind = KindVariable },
		func(row *Record) { row.Expand = true },
		func(row *Record) { row.Description = "different text" },
	} {
		mutated := record
		alter(&mutated)
		if _, err := vault.Open(mutated); !errors.Is(err, ErrUnavailable) {
			t.Fatal("metadata was not authenticated")
		}
	}
}

func TestVariableExpansionStaysInScopedGraph(t *testing.T) {
	protected := Definition{Key: "KEY", Kind: KindVariable, Visibility: Hidden, Protected: true, Value: "literal-1234-$VALUE"}
	ok := Definition{Key: "FILE", Kind: KindFile, Visibility: Hidden, Protected: true, Expand: true, Value: "${KEY}\n$$"}
	public := Definition{Key: "MODE", Kind: KindVariable, Visibility: Visible, Value: "${KEY}"}
	output, err := Resolve([]Definition{public, protected, ok}, true)
	if err != nil || len(output) != 3 || output[0].Kind != KindFile || !output[0].Mask || output[0].Value != "literal-1234-$VALUE\n$" {
		t.Fatal("did not preserve literal bytes and mask across protected expansion")
	}
	branch, err := Resolve([]Definition{public, protected, ok}, false)
	if err != nil || len(branch) != 1 || branch[0].Key != "MODE" || branch[0].Value != "${KEY}" {
		t.Fatal("unprotected execution obtained protected values")
	}
	for _, invalid := range []Definition{
		{Key: "A", Kind: KindVariable, Visibility: Masked, Protected: true, Expand: true, Value: "$KEY"},
		{Key: "A", Kind: KindVariable, Visibility: Hidden, Expand: true, Value: "$KEY"},
		{Key: "A", Kind: KindVariable, Visibility: Hidden, Protected: true, Expand: true, Value: "$FILE"},
		{Key: "A", Kind: KindVariable, Visibility: Visible, Expand: true, Value: "$HOME"},
		{Key: "A", Kind: KindVariable, Visibility: Visible, Expand: true, Value: "$(unhandled)"},
		{Key: "A", Kind: KindVariable, Visibility: Visible, Expand: true, Value: "${A}"},
	} {
		if _, err := Resolve([]Definition{protected, ok, invalid}, true); !errors.Is(err, ErrInvalid) {
			t.Fatalf("dangerous or ambiguous expansion passed: %s", invalid.Key)
		}
	}
	for _, reserved := range []string{"PATH", "ENV", "BASH_FUNC_TEST", "LD_PRELOAD", "CI_JOB_ID", "VERSIONLAB_ARTIFACT_DIR"} {
		if ValidateKey(reserved) == nil {
			t.Fatalf("bootstrap key %s was permitted", reserved)
		}
	}
}
