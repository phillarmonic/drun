package engine

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/phillarmonic/drun/v2/internal/lexer"
	"github.com/phillarmonic/drun/v2/internal/parser"
)

// TestSymlinkConditionBranchesOnLstat proves that `path "<link>" is a symlink`
// tells a link from a regular file at the same path and that a dangling link is
// still a link.
func TestSymlinkConditionBranchesOnLstat(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("creating symlinks needs privileges on Windows")
	}

	dir := t.TempDir()
	target := filepath.Join(dir, "app-v1.jar")
	if err := os.WriteFile(target, []byte("jar"), 0o600); err != nil {
		t.Fatalf("seed target: %v", err)
	}

	link := filepath.Join(dir, "app.jar")
	if err := os.Symlink(target, link); err != nil {
		t.Fatalf("seed symlink: %v", err)
	}

	regular := filepath.Join(dir, "copy.jar")
	if err := os.WriteFile(regular, []byte("jar"), 0o600); err != nil {
		t.Fatalf("seed regular file: %v", err)
	}

	dangling := filepath.Join(dir, "future.jar")
	if err := os.Symlink(filepath.Join(dir, "not-installed-yet.jar"), dangling); err != nil {
		t.Fatalf("seed dangling symlink: %v", err)
	}

	tests := []struct {
		name   string
		path   string
		want   string
		negate bool
	}{
		{name: "link is a symlink", path: link, want: "branch: symlink"},
		{name: "regular file is not a symlink", path: regular, want: "branch: regular"},
		{name: "dangling link is a symlink", path: dangling, want: "branch: symlink"},
		{name: "missing path is not a symlink", path: filepath.Join(dir, "absent.jar"), want: "branch: regular"},
		{name: "link is not a non-symlink", path: link, negate: true, want: "branch: regular"},
		{name: "regular file is not a symlink when negated", path: regular, negate: true, want: "branch: symlink"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			condition := fmt.Sprintf("path %q is a symlink", tt.path)
			if tt.negate {
				condition = fmt.Sprintf("path %q is not a symlink", tt.path)
			}

			input := fmt.Sprintf(`version: 2.0

task "probe":
  if %s:
    info "branch: symlink"
  else:
    info "branch: regular"`, condition)

			l := lexer.NewLexer(input)
			p := parser.NewParser(l)
			program := p.ParseProgram()
			if len(p.Errors()) > 0 {
				t.Fatalf("parser errors: %v", p.Errors())
			}

			var output bytes.Buffer
			if err := NewEngine(&output).ExecuteWithParams(program, "probe", nil); err != nil {
				t.Fatalf("execution: %v", err)
			}

			if !strings.Contains(output.String(), tt.want) {
				t.Errorf("output %q does not contain %q", output.String(), tt.want)
			}
		})
	}
}

// TestEngineReadlinkCapturesTarget proves that readlink writes the exact stored
// target into the capture variable, including for a dangling link.
func TestEngineReadlinkCapturesTarget(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("creating symlinks needs privileges on Windows")
	}

	source := `version: 2.0

task "probe":
  requires $link
  readlink "{$link}" as $target
  info "target={$target}"
`

	l := lexer.NewLexer(source)
	p := parser.NewParser(l)
	program := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("parser errors: %v", p.Errors())
	}

	dir := t.TempDir()
	existing := filepath.Join(dir, "existing.jar")
	if err := os.WriteFile(existing, []byte("jar"), 0o600); err != nil {
		t.Fatalf("seed target: %v", err)
	}
	danglingTarget := filepath.Join(dir, "not-installed-yet.jar")

	tests := []struct {
		name   string
		target string
	}{
		{name: "existing target", target: existing},
		{name: "dangling target", target: danglingTarget},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			link := filepath.Join(dir, "current.jar")
			if err := os.Remove(link); err != nil && !os.IsNotExist(err) {
				t.Fatalf("clear link: %v", err)
			}
			if err := os.Symlink(tt.target, link); err != nil {
				t.Fatalf("seed symlink: %v", err)
			}

			var output bytes.Buffer
			if err := NewEngine(&output).ExecuteWithParams(program, "probe", map[string]string{
				"link": link,
			}); err != nil {
				t.Fatalf("execution: %v", err)
			}

			want := "target=" + tt.target
			if !strings.Contains(output.String(), want) {
				t.Errorf("output %q does not contain %q", output.String(), want)
			}
		})
	}
}
