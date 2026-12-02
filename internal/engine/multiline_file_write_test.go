package engine

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/phillarmonic/drun/v2/internal/lexer"
	"github.com/phillarmonic/drun/v2/internal/parser"
)

// TestEngineMultilineWriteAndAppendContent writes a content literal that spans
// several lines and appends another one, then reads the file back to prove the
// newlines inside the literals reach disk intact.
func TestEngineMultilineWriteAndAppendContent(t *testing.T) {
	source := `version: 2.0

task "multiline":
  requires $path
  write "line one
line two
" to file "{$path}"
  append "alpha
beta" to file "{$path}"
`

	l := lexer.NewLexer(source)
	p := parser.NewParser(l)
	program := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("parser errors: %v", p.Errors())
	}

	path := filepath.Join(t.TempDir(), "out.txt")
	if err := NewEngine(&bytes.Buffer{}).ExecuteWithParams(program, "multiline", map[string]string{"path": path}); err != nil {
		t.Fatalf("execution: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := "line one\nline two\nalpha\nbeta"; string(data) != want {
		t.Fatalf("file content = %q, want %q", data, want)
	}
}
