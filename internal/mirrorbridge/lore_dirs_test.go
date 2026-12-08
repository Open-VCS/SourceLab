package mirrorbridge

import (
	"errors"
	"reflect"
	"testing"
)

func TestLoreDirectoriesAcceptNativeEmptyLeavesAndRejectAliases(t *testing.T) {
	if err := validateLoreDirectories([]string{"docs/file"}, []string{"empty", "empty/nested", "docs"}); err != nil {
		t.Fatal(err)
	}
	for _, in := range []struct{ files, dirs []string }{
		{[]string{"docs/file"}, nil},
		{nil, []string{"missing/nested"}},
		{nil, []string{"empty", "empty"}},
		{nil, []string{"empty", "EMPTY"}},
		{nil, []string{".lore"}},
		{[]string{"data"}, []string{"data", "data/empty"}},
	} {
		if err := validateLoreDirectories(in.files, in.dirs); err == nil {
			t.Fatalf("accepted invalid native directory fixture: %+v", in)
		}
	}
	if got := loreEmptyLeaves([]File{{Path: "docs/a"}}, []string{"docs", "docs/empty", "empty", "empty/nested"}); !reflect.DeepEqual(got, []string{"docs/empty", "empty/nested"}) {
		t.Fatalf("empty directory leaves: %v", got)
	}
}

func TestPreservedNativeDirectoryNeverReplacedByIncomingFile(t *testing.T) {
	preserved := []string{"native/empty"}
	if err := validatePreservedDirectories([]File{{Path: "native/empty/file.txt"}}, preserved); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"native", "native/empty", "NATIVE/EMPTY/file.txt"} {
		if err := validatePreservedDirectories([]File{{Path: name}}, preserved); !errors.Is(err, ErrLoreDirectoryConflict) {
			t.Fatalf("accepted incoming file conflicting with an empty folder: %q, %v", name, err)
		}
	}
}
