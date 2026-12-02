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

// TestEngineWriteAndAppendModeClause proves that a mode clause reaches disk and
// that a write without one keeps the private 0600 default.
func TestEngineWriteAndAppendModeClause(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("permission bits are not POSIX on Windows")
	}

	source := `version: 2.0

task "modes":
  requires $shared
  requires $secret
  write "shared config" to file "{$shared}" with mode "0644"
  append "more config" to file "{$shared}" with mode "0644"
  write "token" to file "{$secret}"
`

	l := lexer.NewLexer(source)
	p := parser.NewParser(l)
	program := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("parser errors: %v", p.Errors())
	}

	dir := t.TempDir()
	shared := filepath.Join(dir, "shared.conf")
	secret := filepath.Join(dir, "secret.txt")
	if err := NewEngine(&bytes.Buffer{}).ExecuteWithParams(program, "modes", map[string]string{
		"shared": shared,
		"secret": secret,
	}); err != nil {
		t.Fatalf("execution: %v", err)
	}

	cases := []struct {
		path string
		want os.FileMode
	}{
		{path: shared, want: 0o644},
		{path: secret, want: 0o600},
	}
	for _, tc := range cases {
		info, err := os.Stat(tc.path)
		if err != nil {
			t.Fatalf("stat %s: %v", tc.path, err)
		}
		if got := info.Mode().Perm(); got != tc.want {
			t.Errorf("%s mode = %04o, want %04o", filepath.Base(tc.path), got, tc.want)
		}
	}

	data, err := os.ReadFile(shared)
	if err != nil {
		t.Fatalf("read %s: %v", shared, err)
	}
	if want := "shared configmore config"; string(data) != want {
		t.Errorf("shared content = %q, want %q", data, want)
	}
}
