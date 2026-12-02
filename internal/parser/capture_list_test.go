package parser

import (
	"testing"

	"github.com/phillarmonic/drun/v2/internal/ast"
	"github.com/phillarmonic/drun/v2/internal/lexer"
)

// TestParser_CaptureShellAsList covers the list modifier on both capture
// forms: the single-line command and the multiline block.
func TestParser_CaptureShellAsList(t *testing.T) {
	input := `version: 2.0

task "test":
  capture from shell "ls -1 build" as list $lines
  capture from shell "whoami" as $user
  capture from shell as list $rows:
    ls -1 build`

	l := lexer.NewLexer(input)
	p := NewParser(l)
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("Parser errors: %v", p.Errors())
	}

	task := program.Tasks[0]
	if len(task.Body) != 3 {
		t.Fatalf("Expected 3 statements, got %d", len(task.Body))
	}

	singleLine, ok := task.Body[0].(*ast.VariableStatement)
	if !ok {
		t.Fatalf("Expected statement 0 to be VariableStatement, got %T", task.Body[0])
	}
	if !singleLine.CaptureList {
		t.Error("Expected single-line capture to set CaptureList")
	}
	if singleLine.Variable != "$lines" {
		t.Errorf("Expected capture variable '$lines', got %q", singleLine.Variable)
	}
	if singleLine.Operation != "capture_shell" {
		t.Errorf("Expected operation 'capture_shell', got %q", singleLine.Operation)
	}

	plain, ok := task.Body[1].(*ast.VariableStatement)
	if !ok {
		t.Fatalf("Expected statement 1 to be VariableStatement, got %T", task.Body[1])
	}
	if plain.CaptureList {
		t.Error("Expected plain capture to leave CaptureList false")
	}
	if plain.Variable != "$user" {
		t.Errorf("Expected capture variable '$user', got %q", plain.Variable)
	}

	multiline, ok := task.Body[2].(*ast.VariableStatement)
	if !ok {
		t.Fatalf("Expected statement 2 to be VariableStatement, got %T", task.Body[2])
	}
	if !multiline.CaptureList {
		t.Error("Expected multiline capture to set CaptureList")
	}
	if multiline.Variable != "$rows" {
		t.Errorf("Expected capture variable '$rows', got %q", multiline.Variable)
	}
}

// TestParser_CaptureShellStringRendersListModifier keeps the debug rendering in
// step with the accepted syntax.
func TestParser_CaptureShellStringRendersListModifier(t *testing.T) {
	input := `version: 2.0

task "test":
  capture from shell "whoami" as list $lines`

	l := lexer.NewLexer(input)
	p := NewParser(l)
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("Parser errors: %v", p.Errors())
	}

	stmt := program.Tasks[0].Body[0].(*ast.VariableStatement)
	if got, want := stmt.String(), `capture from shell "whoami" as list $lines`; got != want {
		t.Errorf("Statement string = %q, want %q", got, want)
	}
}
