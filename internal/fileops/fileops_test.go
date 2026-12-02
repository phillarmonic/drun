package fileops

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestCreateFile(t *testing.T) {
	// Create a temporary directory for testing
	tmpDir, err := os.MkdirTemp("", "fileops_test_*")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	// Test creating a file with content
	testFile := filepath.Join(tmpDir, "test.txt")
	content := "Hello, World!"

	result, err := CreateFile(testFile, content)
	if err != nil {
		t.Fatalf("CreateFile failed: %v", err)
	}

	if !result.Success {
		t.Errorf("Expected success, got failure: %s", result.Message)
	}

	// Verify file was created
	if !FileExists(testFile) {
		t.Errorf("File was not created")
	}

	// Verify content
	readContent, err := os.ReadFile(testFile)
	if err != nil {
		t.Fatalf("Failed to read created file: %v", err)
	}

	if string(readContent) != content {
		t.Errorf("Expected content %q, got %q", content, string(readContent))
	}
}

func TestCreateDir(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "fileops_test_*")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	// Test creating a directory
	testDir := filepath.Join(tmpDir, "subdir", "nested")

	result, err := CreateDir(testDir)
	if err != nil {
		t.Fatalf("CreateDir failed: %v", err)
	}

	if !result.Success {
		t.Errorf("Expected success, got failure: %s", result.Message)
	}

	// Verify directory was created
	if !DirExists(testDir) {
		t.Errorf("Directory was not created")
	}
}

func TestCopyFile(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "fileops_test_*")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	// Create source file
	srcFile := filepath.Join(tmpDir, "source.txt")
	content := "Test content for copying"
	_, err = CreateFile(srcFile, content)
	if err != nil {
		t.Fatalf("Failed to create source file: %v", err)
	}

	// Copy file
	dstFile := filepath.Join(tmpDir, "destination.txt")
	result, err := CopyFile(srcFile, dstFile)
	if err != nil {
		t.Fatalf("CopyFile failed: %v", err)
	}

	if !result.Success {
		t.Errorf("Expected success, got failure: %s", result.Message)
	}

	// Verify destination file exists and has correct content
	if !FileExists(dstFile) {
		t.Errorf("Destination file was not created")
	}

	dstContent, err := os.ReadFile(dstFile)
	if err != nil {
		t.Fatalf("Failed to read destination file: %v", err)
	}

	if string(dstContent) != content {
		t.Errorf("Expected content %q, got %q", content, string(dstContent))
	}
}

func TestMoveFile(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "fileops_test_*")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	// Create source file
	srcFile := filepath.Join(tmpDir, "source.txt")
	content := "Test content for moving"
	_, err = CreateFile(srcFile, content)
	if err != nil {
		t.Fatalf("Failed to create source file: %v", err)
	}

	// Move file
	dstFile := filepath.Join(tmpDir, "moved.txt")
	result, err := MoveFile(srcFile, dstFile)
	if err != nil {
		t.Fatalf("MoveFile failed: %v", err)
	}

	if !result.Success {
		t.Errorf("Expected success, got failure: %s", result.Message)
	}

	// Verify source file no longer exists
	if FileExists(srcFile) {
		t.Errorf("Source file still exists after move")
	}

	// Verify destination file exists and has correct content
	if !FileExists(dstFile) {
		t.Errorf("Destination file was not created")
	}

	dstContent, err := os.ReadFile(dstFile)
	if err != nil {
		t.Fatalf("Failed to read destination file: %v", err)
	}

	if string(dstContent) != content {
		t.Errorf("Expected content %q, got %q", content, string(dstContent))
	}
}

func TestDeleteFile(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "fileops_test_*")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	// Create file to delete
	testFile := filepath.Join(tmpDir, "to_delete.txt")
	_, err = CreateFile(testFile, "Delete me")
	if err != nil {
		t.Fatalf("Failed to create test file: %v", err)
	}

	// Verify file exists before deletion
	if !FileExists(testFile) {
		t.Fatalf("Test file was not created")
	}

	// Delete file
	result, err := DeleteFile(testFile)
	if err != nil {
		t.Fatalf("DeleteFile failed: %v", err)
	}

	if !result.Success {
		t.Errorf("Expected success, got failure: %s", result.Message)
	}

	// Verify file no longer exists
	if FileExists(testFile) {
		t.Errorf("File still exists after deletion")
	}
}

func TestReadFile(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "fileops_test_*")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	// Create file with content
	testFile := filepath.Join(tmpDir, "read_test.txt")
	content := "Content to read\nLine 2\nLine 3"
	_, err = CreateFile(testFile, content)
	if err != nil {
		t.Fatalf("Failed to create test file: %v", err)
	}

	// Read file
	result, err := ReadFile(testFile)
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}

	if !result.Success {
		t.Errorf("Expected success, got failure: %s", result.Message)
	}

	if result.Content != content {
		t.Errorf("Expected content %q, got %q", content, result.Content)
	}
}

func TestWriteFile(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "fileops_test_*")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	// Write to new file
	testFile := filepath.Join(tmpDir, "write_test.txt")
	content := "Written content"

	result, err := WriteFile(testFile, content)
	if err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}

	if !result.Success {
		t.Errorf("Expected success, got failure: %s", result.Message)
	}

	// Verify content was written
	readContent, err := os.ReadFile(testFile)
	if err != nil {
		t.Fatalf("Failed to read written file: %v", err)
	}

	if string(readContent) != content {
		t.Errorf("Expected content %q, got %q", content, string(readContent))
	}
}

func TestAppendToFile(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "fileops_test_*")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	// Create initial file
	testFile := filepath.Join(tmpDir, "append_test.txt")
	initialContent := "Initial content\n"
	_, err = CreateFile(testFile, initialContent)
	if err != nil {
		t.Fatalf("Failed to create initial file: %v", err)
	}

	// Append to file
	appendContent := "Appended content\n"
	result, err := AppendToFile(testFile, appendContent)
	if err != nil {
		t.Fatalf("AppendToFile failed: %v", err)
	}

	if !result.Success {
		t.Errorf("Expected success, got failure: %s", result.Message)
	}

	// Verify final content
	finalContent, err := os.ReadFile(testFile)
	if err != nil {
		t.Fatalf("Failed to read final file: %v", err)
	}

	expected := initialContent + appendContent
	if string(finalContent) != expected {
		t.Errorf("Expected content %q, got %q", expected, string(finalContent))
	}
}

func TestFileExists(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "fileops_test_*")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	// Test non-existent file
	nonExistentFile := filepath.Join(tmpDir, "does_not_exist.txt")
	if FileExists(nonExistentFile) {
		t.Errorf("FileExists returned true for non-existent file")
	}

	// Create file and test
	testFile := filepath.Join(tmpDir, "exists.txt")
	_, err = CreateFile(testFile, "content")
	if err != nil {
		t.Fatalf("Failed to create test file: %v", err)
	}

	if !FileExists(testFile) {
		t.Errorf("FileExists returned false for existing file")
	}

	// Test that it returns false for directories
	testDir := filepath.Join(tmpDir, "testdir")
	_, err = CreateDir(testDir)
	if err != nil {
		t.Fatalf("Failed to create test directory: %v", err)
	}

	if FileExists(testDir) {
		t.Errorf("FileExists returned true for directory")
	}
}

func TestDirExists(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "fileops_test_*")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	// Test non-existent directory
	nonExistentDir := filepath.Join(tmpDir, "does_not_exist")
	if DirExists(nonExistentDir) {
		t.Errorf("DirExists returned true for non-existent directory")
	}

	// Create directory and test
	testDir := filepath.Join(tmpDir, "exists")
	_, err = CreateDir(testDir)
	if err != nil {
		t.Fatalf("Failed to create test directory: %v", err)
	}

	if !DirExists(testDir) {
		t.Errorf("DirExists returned false for existing directory")
	}

	// Test that it returns false for files
	testFile := filepath.Join(tmpDir, "testfile.txt")
	_, err = CreateFile(testFile, "content")
	if err != nil {
		t.Fatalf("Failed to create test file: %v", err)
	}

	if DirExists(testFile) {
		t.Errorf("DirExists returned true for file")
	}
}

func TestDryRun(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "fileops_test_*")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	// Test dry run create file
	testFile := filepath.Join(tmpDir, "dry_run_test.txt")
	op := &FileOperation{
		Type:    "create",
		Target:  testFile,
		Content: "test content",
		IsDir:   false,
	}

	result, err := op.Execute(true) // dry run
	if err != nil {
		t.Fatalf("Dry run failed: %v", err)
	}

	if !result.DryRun {
		t.Errorf("Expected DryRun to be true")
	}

	if result.Success {
		t.Errorf("Expected Success to be false for dry run")
	}

	// Verify file was not actually created
	if FileExists(testFile) {
		t.Errorf("File was created during dry run")
	}

	// Verify message contains dry run indicator
	if !strings.Contains(result.Message, "[DRY RUN]") {
		t.Errorf("Expected dry run message to contain '[DRY RUN]', got: %s", result.Message)
	}
}

func TestWriteFileDefaultMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("permission bits are not POSIX on Windows")
	}

	path := filepath.Join(t.TempDir(), "generated-secret.txt")
	if _, err := WriteFile(path, "token"); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Failed to stat written file: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Errorf("default mode = %04o, want 0600", got)
	}
}

func TestWriteFileExplicitMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("permission bits are not POSIX on Windows")
	}

	path := filepath.Join(t.TempDir(), "shared.conf")
	op := &FileOperation{
		Type:    "write",
		Target:  path,
		Content: "shared config",
		Mode:    "0644",
	}
	if _, err := op.Execute(false); err != nil {
		t.Fatalf("write with explicit mode failed: %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Failed to stat written file: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o644 {
		t.Errorf("explicit mode = %04o, want 0644", got)
	}
}

func TestAppendToFileExplicitMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("permission bits are not POSIX on Windows")
	}

	path := filepath.Join(t.TempDir(), "desktop-entry.desktop")
	op := &FileOperation{
		Type:    "append",
		Target:  path,
		Content: "[Desktop Entry]\n",
		Mode:    "0644",
	}
	if _, err := op.Execute(false); err != nil {
		t.Fatalf("append with explicit mode failed: %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Failed to stat appended file: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o644 {
		t.Errorf("explicit mode = %04o, want 0644", got)
	}
}

func TestWriteFileExplicitModeAppliesToExistingFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("permission bits are not POSIX on Windows")
	}

	path := filepath.Join(t.TempDir(), "rewritten.conf")
	if _, err := WriteFile(path, "secret"); err != nil {
		t.Fatalf("initial write failed: %v", err)
	}

	op := &FileOperation{
		Type:    "write",
		Target:  path,
		Content: "shared",
		Mode:    "0644",
	}
	if _, err := op.Execute(false); err != nil {
		t.Fatalf("rewrite with explicit mode failed: %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Failed to stat rewritten file: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o644 {
		t.Errorf("mode after rewrite = %04o, want 0644", got)
	}
}

func TestParseMode(t *testing.T) {
	valid := map[string]os.FileMode{
		"0644": 0o644,
		"0600": 0o600,
		"755":  0o755,
	}
	for input, want := range valid {
		got, err := ParseMode(input)
		if err != nil {
			t.Errorf("ParseMode(%q) returned error: %v", input, err)
			continue
		}
		if got != want {
			t.Errorf("ParseMode(%q) = %04o, want %04o", input, got, want)
		}
	}

	for _, input := range []string{"", "0o644", "rw-r--r--", "0799", "1000"} {
		if _, err := ParseMode(input); err == nil {
			t.Errorf("ParseMode(%q) accepted an invalid mode", input)
		}
	}
}

func TestCreateSymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("creating symlinks needs privileges on Windows")
	}

	dir := t.TempDir()
	target := filepath.Join(dir, "current.jar")
	if _, err := WriteFile(target, "payload"); err != nil {
		t.Fatalf("seed target: %v", err)
	}
	link := filepath.Join(dir, "bin", "app.jar")

	if _, err := CreateSymlink(target, link); err != nil {
		t.Fatalf("CreateSymlink failed: %v", err)
	}

	info, err := os.Lstat(link)
	if err != nil {
		t.Fatalf("lstat link: %v", err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("link mode = %v, want a symlink", info.Mode())
	}

	got, err := os.Readlink(link)
	if err != nil {
		t.Fatalf("readlink: %v", err)
	}
	if got != target {
		t.Errorf("link points at %q, want %q", got, target)
	}

	data, err := os.ReadFile(link)
	if err != nil {
		t.Fatalf("read through link: %v", err)
	}
	if string(data) != "payload" {
		t.Errorf("content through link = %q, want %q", data, "payload")
	}
}

func TestCreateSymlinkReplacesExistingLink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("creating symlinks needs privileges on Windows")
	}

	dir := t.TempDir()
	first := filepath.Join(dir, "v1.jar")
	second := filepath.Join(dir, "v2.jar")
	for _, path := range []string{first, second} {
		if _, err := WriteFile(path, filepath.Base(path)); err != nil {
			t.Fatalf("seed %s: %v", path, err)
		}
	}
	untouched := filepath.Join(dir, "keep.txt")
	if _, err := WriteFile(untouched, "keep"); err != nil {
		t.Fatalf("seed untouched file: %v", err)
	}

	link := filepath.Join(dir, "current.jar")
	if _, err := CreateSymlink(first, link); err != nil {
		t.Fatalf("first CreateSymlink failed: %v", err)
	}
	if _, err := CreateSymlink(second, link); err != nil {
		t.Fatalf("replacing CreateSymlink failed: %v", err)
	}

	got, err := os.Readlink(link)
	if err != nil {
		t.Fatalf("readlink: %v", err)
	}
	if got != second {
		t.Errorf("link points at %q, want %q", got, second)
	}

	data, err := os.ReadFile(untouched)
	if err != nil {
		t.Fatalf("read untouched file: %v", err)
	}
	if string(data) != "keep" {
		t.Errorf("untouched file = %q, want %q", data, "keep")
	}
}

func TestCreateSymlinkAllowsDanglingTarget(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("creating symlinks needs privileges on Windows")
	}

	dir := t.TempDir()
	target := filepath.Join(dir, "not-installed-yet.jar")
	link := filepath.Join(dir, "app.jar")

	if _, err := CreateSymlink(target, link); err != nil {
		t.Fatalf("CreateSymlink with a missing target failed: %v", err)
	}

	got, err := os.Readlink(link)
	if err != nil {
		t.Fatalf("readlink: %v", err)
	}
	if got != target {
		t.Errorf("link points at %q, want %q", got, target)
	}
}

func TestCreateSymlinkRefusesRegularFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("creating symlinks needs privileges on Windows")
	}

	dir := t.TempDir()
	target := filepath.Join(dir, "target.jar")
	if _, err := WriteFile(target, "new"); err != nil {
		t.Fatalf("seed target: %v", err)
	}
	squatter := filepath.Join(dir, "app.jar")
	if _, err := WriteFile(squatter, "precious"); err != nil {
		t.Fatalf("seed regular file: %v", err)
	}

	_, err := CreateSymlink(target, squatter)
	if err == nil {
		t.Fatal("expected a regular file at the link path to be refused")
	}
	if !strings.Contains(err.Error(), "not a symlink") {
		t.Errorf("error = %v, want one saying the path is not a symlink", err)
	}

	data, readErr := os.ReadFile(squatter)
	if readErr != nil {
		t.Fatalf("read squatter: %v", readErr)
	}
	if string(data) != "precious" {
		t.Errorf("regular file content = %q, want %q", data, "precious")
	}
}
