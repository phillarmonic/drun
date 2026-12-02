package engine

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/phillarmonic/drun/v2/internal/lexer"
	"github.com/phillarmonic/drun/v2/internal/parser"
)

// TestEngineCreateSymlink proves that the symlink action reaches disk through a
// task body, replaces an existing link, and keeps a dangling target valid.
func TestEngineCreateSymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("creating symlinks needs privileges on Windows")
	}

	source := `version: 2.0

task "link":
  requires $target
  requires $link
  create symlink "{$target}" at "{$link}"
`

	l := lexer.NewLexer(source)
	p := parser.NewParser(l)
	program := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("parser errors: %v", p.Errors())
	}

	dir := t.TempDir()
	first := filepath.Join(dir, "v1.jar")
	second := filepath.Join(dir, "v2.jar")
	for _, path := range []string{first, second} {
		if err := os.WriteFile(path, []byte(filepath.Base(path)), 0o600); err != nil {
			t.Fatalf("seed %s: %v", path, err)
		}
	}
	link := filepath.Join(dir, "current.jar")

	run := func(target string) {
		t.Helper()
		if err := NewEngine(&bytes.Buffer{}).ExecuteWithParams(program, "link", map[string]string{
			"target": target,
			"link":   link,
		}); err != nil {
			t.Fatalf("execution: %v", err)
		}
	}

	run(first)
	if got, err := os.Readlink(link); err != nil {
		t.Fatalf("readlink after first run: %v", err)
	} else if got != first {
		t.Errorf("link points at %q, want %q", got, first)
	}

	run(second)
	if got, err := os.Readlink(link); err != nil {
		t.Fatalf("readlink after second run: %v", err)
	} else if got != second {
		t.Errorf("link points at %q, want %q", got, second)
	}

	dangling := filepath.Join(dir, "not-installed-yet.jar")
	run(dangling)
	if got, err := os.Readlink(link); err != nil {
		t.Fatalf("readlink after dangling run: %v", err)
	} else if got != dangling {
		t.Errorf("link points at %q, want %q", got, dangling)
	}
}
