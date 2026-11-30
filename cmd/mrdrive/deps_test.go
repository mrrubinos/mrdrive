package main

import (
	"os/exec"
	"strings"
	"testing"
)

func TestDoesNotImportRclone(t *testing.T) {
	t.Parallel()
	out, err := exec.CommandContext(t.Context(), "go", "list", "-deps", ".").Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	for pkg := range strings.FieldsSeq(string(out)) {
		if strings.HasPrefix(pkg, "github.com/rclone/") {
			t.Errorf("mrdrive imports %s, want no rclone package", pkg)
		}
	}
}
