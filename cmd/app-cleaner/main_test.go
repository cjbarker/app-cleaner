package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestLoadKeep(t *testing.T) {
	file := filepath.Join(t.TempDir(), "keep")
	os.WriteFile(file, []byte("steam-installer\n\n# a comment\nwine*   # trailing comment\n"), 0o644)
	got, err := loadKeep(file)
	if err != nil || !reflect.DeepEqual(got, []string{"steam-installer", "wine*"}) {
		t.Fatalf("got %v, %v", got, err)
	}

	if got, err := loadKeep(filepath.Join(t.TempDir(), "missing")); err != nil || got != nil {
		t.Errorf("missing file: got %v, %v; want empty list", got, err)
	}

	os.WriteFile(file, []byte("lib[\n"), 0o644)
	if _, err := loadKeep(file); err == nil {
		t.Error("bad glob accepted")
	}
}

func TestSplitPatterns(t *testing.T) {
	got, err := splitPatterns(" wine* , lib*,, tree ")
	if err != nil || !reflect.DeepEqual(got, []string{"wine*", "lib*", "tree"}) {
		t.Fatalf("got %v, %v", got, err)
	}
	if got, _ := splitPatterns(""); got != nil {
		t.Errorf("empty value gave %v", got)
	}
	if _, err := splitPatterns("ok,[bad"); err == nil {
		t.Error("bad glob accepted")
	}
}

func TestMatchAny(t *testing.T) {
	patterns := []string{"wine*", "tree"}
	for name, want := range map[string]bool{"wine64": true, "tree": true, "treesize": false, "libwine": false} {
		if got := matchAny(patterns, name); got != want {
			t.Errorf("matchAny(%q) = %v, want %v", name, got, want)
		}
	}
}
