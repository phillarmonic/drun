package lsp

import (
	"strings"
	"testing"
)

func TestProcessAndCleanupHover(t *testing.T) {
	tests := []struct {
		line     string
		anchor   string
		wantText string
	}{
		{line: `create symlink "app.js" at "current.js"`, anchor: "symlink", wantText: "Create a symbolic link"},
		{line: `  readlink "current.js" as $target`, anchor: "readlink", wantText: "Read a symbolic link"},
		{line: `create temp dir as $workspace`, anchor: "temp", wantText: "Create a temporary directory"},
		{line: `write "config" to file "app.conf" with mode "0644"`, anchor: "write", wantText: "Write a file"},
	}

	for _, test := range tests {
		column := strings.Index(test.line, test.anchor) + 1
		got := hoverForSource(test.line, position{Line: 0, Character: column})
		if got == nil {
			t.Fatalf("expected hover for %q", test.line)
		}
		if !strings.Contains(got.Contents.Value, test.wantText) {
			t.Fatalf("hover for %q = %q, want contents containing %q", test.line, got.Contents.Value, test.wantText)
		}
	}
}
