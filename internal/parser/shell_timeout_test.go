package parser

import (
	"testing"
	"time"

	"github.com/phillarmonic/drun/v2/internal/ast"
	"github.com/phillarmonic/drun/v2/internal/lexer"
)

// parseSingleStatement parses one task holding a single statement and returns
// that statement.
func parseSingleStatement(t *testing.T, body string) ast.Statement {
	t.Helper()

	input := "version: 2.0\n\ntask \"test\":\n" + body
	l := lexer.NewLexer(input)
	p := NewParser(l)
	program := p.ParseProgram()

	if len(p.Errors()) != 0 {
		t.Fatalf("Parser errors: %v", p.Errors())
	}
	if len(program.Tasks) != 1 {
		t.Fatalf("Expected 1 task, got %d", len(program.Tasks))
	}
	if len(program.Tasks[0].Body) != 1 {
		t.Fatalf("Expected 1 statement, got %d", len(program.Tasks[0].Body))
	}

	return program.Tasks[0].Body[0]
}

func TestParser_ShellTimeoutClause(t *testing.T) {
	tests := []struct {
		name     string
		body     string
		expected time.Duration
		attached bool
	}{
		{name: "run", body: "  run \"sleep 5\" timeout \"150ms\"", expected: 150 * time.Millisecond},
		{name: "exec", body: "  exec \"date\" timeout \"30s\"", expected: 30 * time.Second},
		{name: "shell", body: "  shell \"pwd\" timeout \"5m\"", expected: 5 * time.Minute},
		{name: "attached run", body: "  run \"npm run dev\" attached timeout \"2s\"", expected: 2 * time.Second, attached: true},
		{name: "multiline header", body: "  run timeout \"3s\":\n    echo hello", expected: 3 * time.Second},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stmt, ok := parseSingleStatement(t, tt.body).(*ast.ShellStatement)
			if !ok {
				t.Fatalf("Expected *ast.ShellStatement")
			}
			if stmt.Timeout != tt.expected {
				t.Errorf("Expected timeout %v, got %v", tt.expected, stmt.Timeout)
			}
			if stmt.Attached != tt.attached {
				t.Errorf("Expected attached %v, got %v", tt.attached, stmt.Attached)
			}
		})
	}
}

func TestParser_ShellWithoutTimeoutKeepsZeroValue(t *testing.T) {
	stmt, ok := parseSingleStatement(t, "  run \"echo hello\"").(*ast.ShellStatement)
	if !ok {
		t.Fatalf("Expected *ast.ShellStatement")
	}
	if stmt.Timeout != 0 {
		t.Errorf("Expected no timeout, got %v", stmt.Timeout)
	}
}

func TestParser_ShellTimeoutRejectsBadDurations(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{name: "not a duration", body: "  run \"echo hello\" timeout \"soon\""},
		{name: "zero", body: "  run \"echo hello\" timeout \"0s\""},
		{name: "negative", body: "  run \"echo hello\" timeout \"-1s\""},
		{name: "not a string", body: "  run \"echo hello\" timeout 30"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input := "version: 2.0\n\ntask \"test\":\n" + tt.body
			l := lexer.NewLexer(input)
			p := NewParser(l)
			p.ParseProgram()

			if len(p.Errors()) == 0 {
				t.Fatalf("Expected a parser error for %q", tt.body)
			}
		})
	}
}
