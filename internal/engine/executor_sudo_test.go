package engine

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// installFakeSudo puts a script named sudo first on PATH and returns the file
// it records its arguments into. mode selects what the escalation does: "ok"
// succeeds, "refuse" reports a password nobody can type, and "fail" exits 7 so
// the child's status has to survive the escalation.
func installFakeSudo(t *testing.T, mode string) string {
	t.Helper()

	if runtime.GOOS == "windows" {
		t.Skip("the fake sudo is a POSIX shell script")
	}

	dir := t.TempDir()
	argsPath := filepath.Join(dir, "sudo-args.txt")

	script := "#!/bin/sh\n" +
		"printf '%s' \"$*\" > \"$DRUN_TEST_SUDO_ARGS\"\n" +
		"case \"$DRUN_TEST_SUDO_MODE\" in\n" +
		"  refuse)\n" +
		"    echo 'sudo: a password is required' >&2\n" +
		"    exit 1\n" +
		"    ;;\n" +
		"  fail)\n" +
		"    exit 7\n" +
		"    ;;\n" +
		"esac\n" +
		"exit 0\n"

	if err := os.WriteFile(filepath.Join(dir, "sudo"), []byte(script), 0o755); err != nil {
		t.Fatalf("failed to write the fake sudo: %v", err)
	}

	t.Setenv("DRUN_TEST_SUDO_ARGS", argsPath)
	t.Setenv("DRUN_TEST_SUDO_MODE", mode)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	return argsPath
}

// readSudoArgs returns what the fake sudo recorded, failing the test when the
// escalation never happened.
func readSudoArgs(t *testing.T, argsPath string) string {
	t.Helper()

	data, err := os.ReadFile(argsPath)
	if err != nil {
		t.Fatalf("the fake sudo recorded no invocation: %v", err)
	}
	return string(data)
}

// TestSudoNonInteractiveRefusesWithoutPasswordlessSudo proves a run with no
// terminal fails fast with a named remedy instead of blocking on a prompt.
func TestSudoNonInteractiveRefusesWithoutPasswordlessSudo(t *testing.T) {
	argsPath := installFakeSudo(t, "refuse")

	input := `version: 2.0

task "test":
	run "make install" with sudo
`

	start := time.Now()
	output, err := executeRangeTask(t, input, "test", nil)
	elapsed := time.Since(start)

	if err == nil {
		t.Fatalf("Expected the escalation to be refused\noutput:\n%s", output)
	}
	if !strings.Contains(err.Error(), "attached") || !strings.Contains(err.Error(), "passwordless sudo") {
		t.Errorf("Expected the error to name both remedies, got %q", err.Error())
	}
	if elapsed > 3*time.Second {
		t.Errorf("Expected a fast refusal instead of a hang, took %v", elapsed)
	}

	args := readSudoArgs(t, argsPath)
	if !strings.HasPrefix(args, "-n ") {
		t.Errorf("Expected a non-interactive escalation to pass -n, got %q", args)
	}
}

// TestSudoAttachedPassesCommandAndKeepsExitCode proves an attached escalation
// hands the command and its arguments to sudo untouched and reports the
// elevated command's own exit code.
func TestSudoAttachedPassesCommandAndKeepsExitCode(t *testing.T) {
	argsPath := installFakeSudo(t, "fail")

	input := `version: 2.0

task "test":
	run "make install --prefix /usr/local" attached with sudo
`

	output, err := executeRangeTask(t, input, "test", nil)
	if err == nil {
		t.Fatalf("Expected the failing elevated command to fail\noutput:\n%s", output)
	}
	if !strings.Contains(err.Error(), "exit code 7") {
		t.Errorf("Expected the child's exit code to survive, got %q", err.Error())
	}

	args := readSudoArgs(t, argsPath)
	if strings.HasPrefix(args, "-n ") {
		t.Errorf("An attached run must let sudo prompt, got %q", args)
	}
	if !strings.Contains(args, "-c ") {
		t.Errorf("Expected the shell invocation to be passed through, got %q", args)
	}
	if !strings.Contains(args, "make install --prefix /usr/local") {
		t.Errorf("Expected the command to reach sudo intact, got %q", args)
	}
}

// TestSudoWithoutTheClauseStaysUnprivileged proves the modifier is what opts a
// command into escalation: the same command without it never calls sudo.
func TestSudoWithoutTheClauseStaysUnprivileged(t *testing.T) {
	argsPath := installFakeSudo(t, "ok")

	input := `version: 2.0

task "test":
	run "echo plain"
`

	if _, err := executeRangeTask(t, input, "test", nil); err != nil {
		t.Fatalf("Execution error: %v", err)
	}
	if _, err := os.Stat(argsPath); err == nil {
		t.Fatalf("Expected no escalation without the clause, but sudo ran")
	}
}

// TestSudoDryRunNamesTheEscalation keeps the plan honest: a dry run reports the
// elevation it would perform instead of a command that looks unprivileged.
func TestSudoDryRunNamesTheEscalation(t *testing.T) {
	input := `version: 2.0

task "test":
	run "make install" with sudo
`

	output, err := executeRangeTask(t, input, "test", func(e *Engine) {
		e.dryRun = true
	})
	if err != nil {
		t.Fatalf("Execution error: %v\noutput:\n%s", err, output)
	}
	if !strings.Contains(output, "with sudo") {
		t.Errorf("Expected the dry run to name the escalation, got:\n%s", output)
	}
}
