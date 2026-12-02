package lsp_test

import (
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

// TestLSPDevSuiteAndConformance runs the declarative lspdev suites and the
// conformance check against the xdrun language server. lspdev is released
// separately from drun, so the test skips when it is not installed instead of
// failing a checkout that has no tool.
func TestLSPDevSuiteAndConformance(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping lspdev protocol tests in short mode")
	}
	lspdev, err := exec.LookPath("lspdev")
	if err != nil {
		t.Skip("lspdev is not installed; install github.com/phillarmonic/lspdev/cmd/lspdev to run the LSP protocol tests")
	}

	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(t.TempDir(), "xdrun")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	build := exec.Command("go", "build", "-o", binary, "./cmd/xdrun")
	build.Dir = root
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build xdrun: %v\n%s", err, output)
	}

	run := func(name string, args ...string) {
		t.Helper()
		command := exec.Command(lspdev, args...)
		command.Dir = root
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("%s failed: %v\n%s", name, err, output)
		}
	}

	run("lspdev test", "test", "testdata/lspdev/suites/", "--", binary, "cmd:lsp")
	run("lspdev check", "check",
		"--fail-on", "warning",
		"--client", "all",
		"--spec", "all",
		"--workspace", "examples",
		"--include", "*.drun",
		"--max-files", "2",
		"--", binary, "cmd:lsp",
	)
}
