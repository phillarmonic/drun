package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// readTempDirRecord returns the trimmed contents of a file a test task wrote.
func readTempDirRecord(t *testing.T, path string) string {
	t.Helper()

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	return strings.TrimSpace(string(content))
}

// `create temp dir` hands a task a unique directory that Drun removes when the
// run ends, so a script no longer needs mktemp plus a trap for it.
func TestCreateTempDirRemovedAfterTask(t *testing.T) {
	records := t.TempDir()
	// drun string literals treat backslashes as escapes, so a Windows temp path
	// must reach the script with '/' separators. Both the file API and the shell
	// accept them.
	dirRecord := filepath.ToSlash(filepath.Join(records, "temp-dir.txt"))
	stateRecord := filepath.ToSlash(filepath.Join(records, "state.txt"))

	source := fmt.Sprintf(`version: 2.0

task "scratch":
  create temp dir as $dir
  write "{dir}" to file "%s"
  run "test -d '{dir}' && echo present > '%s'"
`, dirRecord, stateRecord)

	out, err := executeLifecycleSource(t, source, "scratch")
	if err != nil {
		t.Fatalf("unexpected error: %v\noutput:\n%s", err, out)
	}

	dir := readTempDirRecord(t, dirRecord)
	if dir == "" {
		t.Fatalf("the task captured an empty temp directory, output:\n%s", out)
	}
	if !strings.HasPrefix(dir, os.TempDir()) {
		t.Errorf("temp directory = %q, want a path under %q", dir, os.TempDir())
	}
	if state := readTempDirRecord(t, stateRecord); state != "present" {
		t.Errorf("temp directory state during the task = %q, want %q", state, "present")
	}
	if _, statErr := os.Stat(dir); !os.IsNotExist(statErr) {
		t.Errorf("temp directory %q still exists after the run (stat error: %v)", dir, statErr)
	}
}

// Cleanup is not conditional on success: a failing task still loses the
// directory it registered, and a teardown hook may read it first.
func TestCreateTempDirRemovedAfterFailingTask(t *testing.T) {
	records := t.TempDir()
	// See TestCreateTempDirRemovedAfterTask: the script needs '/' separators.
	dirRecord := filepath.ToSlash(filepath.Join(records, "temp-dir.txt"))
	teardownRecord := filepath.ToSlash(filepath.Join(records, "teardown.txt"))

	source := fmt.Sprintf(`version: 2.0

project "temp-dir-test":
  on drun teardown:
    run "test -d '{dir}' && echo readable > '%s'"

task "fail":
  create temp dir as $dir
  write "{dir}" to file "%s"
  run "exit 3"
`, teardownRecord, dirRecord)

	out, err := executeLifecycleSource(t, source, "fail")
	if err == nil {
		t.Fatalf("expected the run to fail, output:\n%s", out)
	}

	dir := readTempDirRecord(t, dirRecord)
	if dir == "" {
		t.Fatalf("the task captured an empty temp directory, output:\n%s", out)
	}
	if state := readTempDirRecord(t, teardownRecord); state != "readable" {
		t.Errorf("teardown saw temp directory state %q, want %q", state, "readable")
	}
	if _, statErr := os.Stat(dir); !os.IsNotExist(statErr) {
		t.Errorf("temp directory %q still exists after the failed run (stat error: %v)", dir, statErr)
	}
}
