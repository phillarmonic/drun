package engine

import (
	"strings"
	"testing"
	"time"
)

// TestRunTimeoutStopsLongCommand proves that a command outliving its timeout
// is killed near the limit and that the failure names the limit instead of
// leaking a signal-shaped exit code.
func TestRunTimeoutStopsLongCommand(t *testing.T) {
	input := `version: 2.0

task "test":
	run "sleep 5" timeout "150ms"
`

	start := time.Now()
	output, err := executeRangeTask(t, input, "test", nil)
	elapsed := time.Since(start)

	if err == nil {
		t.Fatalf("Expected the timed command to fail\noutput:\n%s", output)
	}
	if !strings.Contains(err.Error(), "timed out after 150ms") {
		t.Errorf("Expected the error to name the timeout, got %q", err.Error())
	}
	if elapsed > 3*time.Second {
		t.Errorf("Expected the command to be killed near the limit, took %v", elapsed)
	}
}

// TestMultilineRunTimeoutStopsLongScript covers the block form, where the
// clause sits on the header line and bounds the whole script.
func TestMultilineRunTimeoutStopsLongScript(t *testing.T) {
	input := `version: 2.0

task "test":
	run timeout "150ms":
		sleep 5
`

	start := time.Now()
	output, err := executeRangeTask(t, input, "test", nil)
	elapsed := time.Since(start)

	if err == nil {
		t.Fatalf("Expected the timed script to fail\noutput:\n%s", output)
	}
	if !strings.Contains(err.Error(), "timed out after 150ms") {
		t.Errorf("Expected the error to name the timeout, got %q", err.Error())
	}
	if elapsed > 3*time.Second {
		t.Errorf("Expected the script to be killed near the limit, took %v", elapsed)
	}
}

// TestRunInsideTimeoutKeepsItsOwnResult proves the clause does not swallow a
// command that finishes in time: output is captured and the command's own exit
// code is the one reported.
func TestRunInsideTimeoutKeepsItsOwnResult(t *testing.T) {
	input := `version: 2.0

task "test":
	run "echo bounded" timeout "5s"
`

	output, err := executeRangeTask(t, input, "test", nil)
	if err != nil {
		t.Fatalf("Execution error: %v\noutput:\n%s", err, output)
	}
	if !strings.Contains(output, "bounded") {
		t.Errorf("Expected the command output, got:\n%s", output)
	}
}

// TestRunInsideTimeoutReportsOwnExitCode proves a failure inside the limit is
// reported as that command's exit code, never as a timeout.
func TestRunInsideTimeoutReportsOwnExitCode(t *testing.T) {
	input := `version: 2.0

task "test":
	run "exit 3" timeout "5s"
`

	output, err := executeRangeTask(t, input, "test", nil)
	if err == nil {
		t.Fatalf("Expected the failing command to fail\noutput:\n%s", output)
	}
	if !strings.Contains(err.Error(), "exit code 3") {
		t.Errorf("Expected the command's own exit code, got %q", err.Error())
	}
	if strings.Contains(err.Error(), "timed out") {
		t.Errorf("Expected no timeout for a command inside the limit, got %q", err.Error())
	}
}
