//go:build !windows

package engine

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/phillarmonic/drun/v2/internal/lexer"
	"github.com/phillarmonic/drun/v2/internal/parser"
)

// An interrupt has to behave like a cancellation, not like an abrupt exit of
// the whole process: the running child dies, the script's finally block runs,
// the project's teardown hook runs, and the run reports the signal status.
func TestForwardInterruptRunsCleanup(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "grandchild.pid")

	source := fmt.Sprintf(`version: 2.0

project "interrupt-test":
  on drun teardown:
    info "teardown ran"

task "hang":
  try:
    run "sleep 30 & echo $! > '%s'; wait"
  finally:
    info "finally ran"
`, pidFile)

	l := lexer.NewLexer(source)
	p := parser.NewParser(l)
	program := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("Parse errors: %v", p.Errors())
	}

	var output bytes.Buffer
	done := make(chan error, 1)
	go func() {
		done <- NewEngine(&output).Execute(program, "hang")
	}()

	pid := waitForPidFile(t, pidFile)
	// Never leave the grandchild behind, even when an assertion below fails.
	t.Cleanup(func() {
		if err := syscall.Kill(pid, 0); err == nil {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	})

	if err := syscall.Kill(os.Getpid(), syscall.SIGINT); err != nil {
		t.Fatalf("sending SIGINT: %v", err)
	}

	var err error
	select {
	case err = <-done:
	case <-time.After(15 * time.Second):
		t.Fatal("the run did not stop after SIGINT")
	}

	out := output.String()

	if err == nil {
		t.Fatalf("expected the run to fail after SIGINT, output:\n%s", out)
	}
	var interruptErr *InterruptError
	if !errors.As(err, &interruptErr) {
		t.Fatalf("error = %T (%v), want *InterruptError", err, err)
	}
	if got := interruptErr.ExitCode(); got != 130 {
		t.Errorf("ExitCode() = %d, want 130 (128+SIGINT)", got)
	}

	if !strings.Contains(out, "finally ran") {
		t.Errorf("finally block did not run after the interrupt, output:\n%s", out)
	}
	if !strings.Contains(out, "teardown ran") {
		t.Errorf("teardown hook did not run after the interrupt, output:\n%s", out)
	}

	finallyAt := strings.Index(out, "finally ran")
	teardownAt := strings.Index(out, "teardown ran")
	if finallyAt == -1 || teardownAt < finallyAt {
		t.Errorf("teardown must run after finally, output:\n%s", out)
	}

	// The shell and the sleep it started share a process group, so killing the
	// group is what leaves nothing behind.
	deadline := time.Now().Add(5 * time.Second)
	for {
		if killErr := syscall.Kill(pid, 0); errors.Is(killErr, syscall.ESRCH) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("grandchild process %d is still alive after the interrupt", pid)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// The CLI derives the process status from the error, so the mapping from a
// signal to that status is part of the contract.
func TestInterruptErrorExitCode(t *testing.T) {
	tests := []struct {
		signal os.Signal
		want   int
	}{
		{syscall.SIGINT, 130},
		{syscall.SIGTERM, 143},
	}

	for _, tt := range tests {
		err := &InterruptError{Signal: tt.signal}
		if got := err.ExitCode(); got != tt.want {
			t.Errorf("ExitCode() for %v = %d, want %d", tt.signal, got, tt.want)
		}
		if !strings.Contains(err.Error(), tt.signal.String()) {
			t.Errorf("Error() = %q, want it to name %v", err.Error(), tt.signal)
		}
	}
}

// waitForPidFile blocks until the task's shell has written the pid of the
// background process it spawned, so the interrupt lands while that child runs.
func waitForPidFile(t *testing.T, path string) int {
	t.Helper()

	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if data, err := os.ReadFile(path); err == nil {
			if pid, convErr := strconv.Atoi(strings.TrimSpace(string(data))); convErr == nil && pid > 0 {
				return pid
			}
		}
		time.Sleep(10 * time.Millisecond)
	}

	t.Fatalf("the task never started its child (no pid in %s)", path)
	return 0
}
