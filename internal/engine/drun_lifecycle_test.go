package engine

import (
	"bytes"
	"strings"
	"testing"

	"github.com/phillarmonic/drun/v2/internal/lexer"
	"github.com/phillarmonic/drun/v2/internal/parser"
)

func TestDrunLifecycleHooks(t *testing.T) {
	tests := []struct {
		name           string
		input          string
		taskName       string
		expectedOutput []string // strings that should be present in output
		shouldFail     bool
	}{
		{
			name: "drun setup and teardown hooks execution",
			input: `version: 2.0

project "myapp":
  on drun setup:
    info "🚀  Starting drun execution pipeline"
    info "📊  Tool version: v2.0"
  
  on drun teardown:
    info "🏁 Drun execution pipeline completed"
    info "📊  Total execution time: 5s"

task "deploy":
  info "Deploying application"`,
			taskName: "deploy",
			expectedOutput: []string{
				"🚀  Starting drun execution pipeline",
				"📊  Tool version: v2.0",
				"Deploying application",
				"🏁 Drun execution pipeline completed",
				"📊  Total execution time: 5s",
			},
			shouldFail: false,
		},
		{
			name: "mixed lifecycle hooks - old and new syntax",
			input: `version: 2.0

project "myapp":
  on drun setup:
    info "Tool starting up"
  
  before any task:
    info "Task starting"
  
  after any task:
    info "Task completed"
  
  on drun teardown:
    info "Tool shutting down"

task "test":
  info "Running test"`,
			taskName: "test",
			expectedOutput: []string{
				"Tool starting up",
				"Task starting",
				"Running test",
				"Task completed",
				"Tool shutting down",
			},
			shouldFail: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Create a buffer to capture output
			var output bytes.Buffer

			// Parse the input
			l := lexer.NewLexer(tt.input)
			p := parser.NewParser(l)
			program := p.ParseProgram()

			// Check for parse errors
			if len(p.Errors()) > 0 {
				t.Fatalf("Parse errors: %v", p.Errors())
			}

			// Create engine and execute
			eng := NewEngine(&output)
			err := eng.Execute(program, tt.taskName)

			// Check if execution should fail
			if tt.shouldFail {
				if err == nil {
					t.Errorf("Expected execution to fail, but it succeeded")
				}
				return
			}

			// Check for unexpected errors
			if err != nil {
				t.Fatalf("Unexpected execution error: %v", err)
			}

			outputStr := output.String()

			// Check expected messages are present and in correct order
			lastIndex := -1
			for _, expected := range tt.expectedOutput {
				index := strings.Index(outputStr, expected)
				if index == -1 {
					t.Errorf("Expected output to contain %q, but got:\n%s", expected, outputStr)
				} else if index < lastIndex {
					t.Errorf("Expected %q to appear after previous message, but order is wrong in:\n%s", expected, outputStr)
				}
				lastIndex = index
			}
		})
	}
}

// executeLifecycleSource parses and runs one task, returning everything the
// engine wrote to its output writer alongside the execution error.
func executeLifecycleSource(t *testing.T, input, taskName string) (string, error) {
	t.Helper()

	l := lexer.NewLexer(input)
	p := parser.NewParser(l)
	program := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("Parse errors: %v", p.Errors())
	}

	var output bytes.Buffer
	err := NewEngine(&output).Execute(program, taskName)
	return output.String(), err
}

// Teardown is the run's cleanup, so it has to happen when the task fails too:
// scripts otherwise hand the same work to `trap`. The failure must remain the
// run's result, so the command still exits non-zero.
func TestDrunTeardownRunsOnTaskFailure(t *testing.T) {
	output, err := executeLifecycleSource(t, `version: 2.0

project "myapp":
  on drun teardown:
    info "teardown ran"

task "deploy":
  info "Deploying application"
  run "exit 7"`, "deploy")

	if err == nil {
		t.Fatalf("expected the failing task to fail the run, output:\n%s", output)
	}
	if !strings.Contains(err.Error(), "exit code 7") {
		t.Fatalf("error = %q, want the original failure status preserved", err)
	}
	if !strings.Contains(output, "teardown ran") {
		t.Fatalf("teardown did not run after the failure, output:\n%s", output)
	}

	deployAt := strings.Index(output, "Deploying application")
	teardownAt := strings.Index(output, "teardown ran")
	if deployAt == -1 || teardownAt < deployAt {
		t.Fatalf("teardown did not run after the task body, output:\n%s", output)
	}
}

// A successful run keeps the ordering it always had and runs teardown once.
func TestDrunTeardownRunsOnceOnSuccess(t *testing.T) {
	output, err := executeLifecycleSource(t, `version: 2.0

project "myapp":
  on drun setup:
    info "setup ran"

  before any task:
    info "before ran"

  after any task:
    info "after ran"

  on drun teardown:
    info "teardown ran"

task "deploy":
  info "task body ran"`, "deploy")
	if err != nil {
		t.Fatalf("Unexpected execution error: %v", err)
	}
	if got := strings.Count(output, "teardown ran"); got != 1 {
		t.Fatalf("teardown ran %d times, want exactly once, output:\n%s", got, output)
	}

	wantOrder := []string{"setup ran", "before ran", "task body ran", "after ran", "teardown ran"}
	lastIndex := -1
	for _, want := range wantOrder {
		index := strings.Index(output, want)
		if index == -1 {
			t.Fatalf("expected output to contain %q, output:\n%s", want, output)
		}
		if index < lastIndex {
			t.Fatalf("expected %q after the previous message, output:\n%s", want, output)
		}
		lastIndex = index
	}
}
