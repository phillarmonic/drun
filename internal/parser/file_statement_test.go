package parser

import (
	"strings"
	"testing"

	"github.com/phillarmonic/drun/v2/internal/ast"
	"github.com/phillarmonic/drun/v2/internal/lexer"
)

func TestParser_MultilineSetAndRunLiteralsKeepContent(t *testing.T) {
	input := `version: 2.0

task "literals":
  set $banner to "first
second"
  run "echo one
echo two"
`

	l := lexer.NewLexer(input)
	p := NewParser(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	if len(program.Tasks) != 1 || len(program.Tasks[0].Body) != 2 {
		t.Fatalf("expected one task with two statements, got %#v", program.Tasks)
	}

	assignment, ok := program.Tasks[0].Body[0].(*ast.VariableStatement)
	if !ok {
		t.Fatalf("first statement is %T, want *ast.VariableStatement", program.Tasks[0].Body[0])
	}
	literal, ok := assignment.Value.(*ast.LiteralExpression)
	if !ok {
		t.Fatalf("assignment value is %T, want *ast.LiteralExpression", assignment.Value)
	}
	if literal.Value != "first\nsecond" {
		t.Errorf("set content = %q, want %q", literal.Value, "first\nsecond")
	}

	shell, ok := program.Tasks[0].Body[1].(*ast.ShellStatement)
	if !ok {
		t.Fatalf("second statement is %T, want *ast.ShellStatement", program.Tasks[0].Body[1])
	}
	if shell.Command != "echo one\necho two" {
		t.Errorf("run command = %q, want %q", shell.Command, "echo one\necho two")
	}
}

func TestParser_MultilineWriteAndAppendContent(t *testing.T) {
	input := `version: 2.0

task "multiline":
  write "line one
line two" to file "out.txt"
  append "alpha
beta" to file "out.txt"
`

	l := lexer.NewLexer(input)
	p := NewParser(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	if len(program.Tasks) != 1 || len(program.Tasks[0].Body) != 2 {
		t.Fatalf("expected one task with two statements, got %#v", program.Tasks)
	}

	want := []struct {
		action  string
		content string
	}{
		{action: "write", content: "line one\nline two"},
		{action: "append", content: "alpha\nbeta"},
	}

	for i, statement := range program.Tasks[0].Body {
		file, ok := statement.(*ast.FileStatement)
		if !ok {
			t.Fatalf("statement %d is %T, want *ast.FileStatement", i, statement)
		}
		if file.Action != want[i].action {
			t.Errorf("statement %d action = %q, want %q", i, file.Action, want[i].action)
		}
		if file.Content != want[i].content {
			t.Errorf("statement %d content = %q, want %q", i, file.Content, want[i].content)
		}
		if file.Target != "out.txt" {
			t.Errorf("statement %d target = %q, want %q", i, file.Target, "out.txt")
		}
	}
}

func TestParser_WriteAndAppendWithMode(t *testing.T) {
	input := `version: 2.0

task "modes":
  write "shared" to file "shared.conf" with mode "0644"
  append "more" to file "shared.conf" with mode "0755"
  write "secret" to file "secret.txt"
`

	l := lexer.NewLexer(input)
	p := NewParser(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	if len(program.Tasks) != 1 || len(program.Tasks[0].Body) != 3 {
		t.Fatalf("expected one task with three statements, got %#v", program.Tasks)
	}

	want := []struct {
		action string
		mode   string
	}{
		{action: "write", mode: "0644"},
		{action: "append", mode: "0755"},
		{action: "write", mode: ""},
	}

	for i, statement := range program.Tasks[0].Body {
		file, ok := statement.(*ast.FileStatement)
		if !ok {
			t.Fatalf("statement %d is %T, want *ast.FileStatement", i, statement)
		}
		if file.Action != want[i].action {
			t.Errorf("statement %d action = %q, want %q", i, file.Action, want[i].action)
		}
		if file.Mode != want[i].mode {
			t.Errorf("statement %d mode = %q, want %q", i, file.Mode, want[i].mode)
		}
	}
}

func TestParser_RejectsNonOctalFileMode(t *testing.T) {
	input := `version: 2.0

task "modes":
  write "shared" to file "shared.conf" with mode "rw-r--r--"
`

	l := lexer.NewLexer(input)
	p := NewParser(l)
	p.ParseProgram()

	errs := p.Errors()
	if len(errs) == 0 {
		t.Fatal("expected a parser error for a non-octal mode")
	}
	if !strings.Contains(strings.Join(errs, " "), "invalid file mode") {
		t.Errorf("errors = %v, want one naming an invalid file mode", errs)
	}
}

func TestParser_CreateTempDir(t *testing.T) {
	input := `version: 2.0

task "scratch":
  create temp dir as $dir
`

	l := lexer.NewLexer(input)
	p := NewParser(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	if len(program.Tasks) != 1 || len(program.Tasks[0].Body) != 1 {
		t.Fatalf("expected one task with one statement, got %#v", program.Tasks)
	}

	file, ok := program.Tasks[0].Body[0].(*ast.FileStatement)
	if !ok {
		t.Fatalf("statement is %T, want *ast.FileStatement", program.Tasks[0].Body[0])
	}
	if file.Action != "temp_dir" {
		t.Errorf("action = %q, want %q", file.Action, "temp_dir")
	}
	if file.CaptureVar != "dir" {
		t.Errorf("capture var = %q, want %q", file.CaptureVar, "dir")
	}
	if !file.IsDir {
		t.Error("temp dir statement should be marked as a directory")
	}
}

func TestParser_RejectsCreateTempWithoutCapture(t *testing.T) {
	input := `version: 2.0

task "scratch":
  create temp dir "somewhere"
`

	l := lexer.NewLexer(input)
	p := NewParser(l)
	p.ParseProgram()

	if len(p.Errors()) == 0 {
		t.Fatal("expected a parser error when 'as $variable' is missing from a temp dir statement")
	}
}

func TestParser_CreateSymlink(t *testing.T) {
	input := `version: 2.0

task "link":
  create symlink "releases/current.jar" at "bin/app.jar"
`

	l := lexer.NewLexer(input)
	p := NewParser(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	if len(program.Tasks) != 1 || len(program.Tasks[0].Body) != 1 {
		t.Fatalf("expected one task with one statement, got %#v", program.Tasks)
	}

	file, ok := program.Tasks[0].Body[0].(*ast.FileStatement)
	if !ok {
		t.Fatalf("statement is %T, want *ast.FileStatement", program.Tasks[0].Body[0])
	}
	if file.Action != "symlink" {
		t.Errorf("action = %q, want %q", file.Action, "symlink")
	}
	if file.Source != "releases/current.jar" {
		t.Errorf("source = %q, want %q", file.Source, "releases/current.jar")
	}
	if file.Target != "bin/app.jar" {
		t.Errorf("target = %q, want %q", file.Target, "bin/app.jar")
	}
}

func TestParser_RejectsSymlinkWithoutAt(t *testing.T) {
	input := `version: 2.0

task "link":
  create symlink "releases/current.jar" to "bin/app.jar"
`

	l := lexer.NewLexer(input)
	p := NewParser(l)
	p.ParseProgram()

	if len(p.Errors()) == 0 {
		t.Fatal("expected a parser error when 'at' is missing from a symlink statement")
	}
}
