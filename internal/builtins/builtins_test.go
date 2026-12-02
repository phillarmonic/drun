package builtins

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestFormatCurrentTime(t *testing.T) {
	// Test default format
	result, err := formatCurrentTime(nil)
	if err != nil {
		t.Fatalf("formatCurrentTime() failed: %v", err)
	}

	// Should be in format "2006-01-02 15:04:05"
	if len(result) != 19 {
		t.Errorf("Expected default format length 19, got %d: %s", len(result), result)
	}

	// Test custom format
	result, err = formatCurrentTime(nil, "2006-01-02")
	if err != nil {
		t.Fatalf("formatCurrentTime() with custom format failed: %v", err)
	}

	// Should be in format "2006-01-02"
	if len(result) != 10 {
		t.Errorf("Expected custom format length 10, got %d: %s", len(result), result)
	}
}

func TestCheckFileExists(t *testing.T) {
	// Create a temporary file
	tmpFile, err := os.CreateTemp("", "test_file_*.txt")
	if err != nil {
		t.Fatalf("Failed to create temp file: %v", err)
	}
	defer func() { _ = os.Remove(tmpFile.Name()) }()
	_ = tmpFile.Close()

	// Test existing file
	result, err := checkFileExists(nil, tmpFile.Name())
	if err != nil {
		t.Fatalf("checkFileExists() failed: %v", err)
	}

	if result != "true" {
		t.Errorf("Expected 'true' for existing file, got %s", result)
	}

	// Test non-existing file
	result, err = checkFileExists(nil, "/non/existent/file.txt")
	if err != nil {
		t.Fatalf("checkFileExists() failed: %v", err)
	}

	if result != "false" {
		t.Errorf("Expected 'false' for non-existing file, got %s", result)
	}

	// Test no arguments
	_, err = checkFileExists(nil)
	if err == nil {
		t.Error("Expected error when no arguments provided")
	}
}

func TestGetOperatingSystem(t *testing.T) {
	result, err := getOperatingSystem(nil)
	if err != nil {
		t.Fatalf("getOperatingSystem() failed: %v", err)
	}
	if result != runtime.GOOS {
		t.Errorf("Expected %q, got %q", runtime.GOOS, result)
	}
}

func TestGetArchitecture(t *testing.T) {
	result, err := CallBuiltin("arch", nil)
	if err != nil {
		t.Fatalf("CallBuiltin(\"arch\") failed: %v", err)
	}
	if result != runtime.GOARCH {
		t.Errorf("Expected %q, got %q", runtime.GOARCH, result)
	}
}

// shellProvider is a test Context that reports a fixed active shell.
type shellProvider struct {
	name string
}

func (s shellProvider) GetProjectName() string            { return "" }
func (s shellProvider) GetSecretsManager() SecretsManager { return nil }
func (s shellProvider) IsDryRun() bool                    { return false }
func (s shellProvider) GetActiveShell() string            { return s.name }

func TestGetActiveShell(t *testing.T) {
	// With a provider, the reported shell is used.
	result, err := getActiveShell(shellProvider{name: "bash"})
	if err != nil {
		t.Fatalf("getActiveShell() failed: %v", err)
	}
	if result != "bash" {
		t.Errorf("Expected 'bash', got %q", result)
	}

	// Without a provider, it falls back to a non-empty default shell name.
	result, err = getActiveShell(nil)
	if err != nil {
		t.Fatalf("getActiveShell() fallback failed: %v", err)
	}
	if result == "" {
		t.Error("Expected a non-empty default shell name")
	}
}

func TestCheckDirExists(t *testing.T) {
	// Create a temporary directory
	tmpDir, err := os.MkdirTemp("", "test_dir_*")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	// Test existing directory
	result, err := checkDirExists(nil, tmpDir)
	if err != nil {
		t.Fatalf("checkDirExists() failed: %v", err)
	}

	if result != "true" {
		t.Errorf("Expected 'true' for existing directory, got %s", result)
	}

	// Test non-existing directory
	result, err = checkDirExists(nil, "/non/existent/directory")
	if err != nil {
		t.Fatalf("checkDirExists() failed: %v", err)
	}

	if result != "false" {
		t.Errorf("Expected 'false' for non-existing directory, got %s", result)
	}
}

func TestGetEnvironmentVariable(t *testing.T) {
	// Set a test environment variable
	testKey := "DRUN_TEST_VAR"
	testValue := "test_value_123"
	_ = os.Setenv(testKey, testValue)
	defer func() { _ = os.Unsetenv(testKey) }()

	// Test existing env var
	result, err := getEnvironmentVariable(nil, testKey)
	if err != nil {
		t.Fatalf("getEnvironmentVariable() failed: %v", err)
	}

	if result != testValue {
		t.Errorf("Expected %s, got %s", testValue, result)
	}

	// Test non-existing env var with default
	result, err = getEnvironmentVariable(nil, "NON_EXISTENT_VAR", "default_value")
	if err != nil {
		t.Fatalf("getEnvironmentVariable() with default failed: %v", err)
	}

	if result != "default_value" {
		t.Errorf("Expected 'default_value', got %s", result)
	}

	// Test no arguments
	_, err = getEnvironmentVariable(nil)
	if err == nil {
		t.Error("Expected error when no arguments provided")
	}
}

func TestGetCurrentDirectory(t *testing.T) {
	// Test default (full path)
	result, err := getCurrentDirectory(nil)
	if err != nil {
		t.Fatalf("getCurrentDirectory() failed: %v", err)
	}

	// Should be an absolute path
	if !filepath.IsAbs(result) {
		t.Errorf("Expected absolute path, got %s", result)
	}

	// Test basename
	result, err = getCurrentDirectory(nil, "basename")
	if err != nil {
		t.Fatalf("getCurrentDirectory('basename') failed: %v", err)
	}

	// Should not contain path separators
	if strings.Contains(result, string(filepath.Separator)) {
		t.Errorf("Expected basename without separators, got %s", result)
	}
}

func TestGetHostname(t *testing.T) {
	result, err := getHostname(nil)
	if err != nil {
		t.Fatalf("getHostname() failed: %v", err)
	}

	// Should not be empty
	if result == "" {
		t.Error("Expected non-empty hostname")
	}
}

func TestCallBuiltin(t *testing.T) {
	// Test existing builtin
	result, err := CallBuiltin("hostname", nil)
	if err != nil {
		t.Fatalf("CallBuiltin('hostname') failed: %v", err)
	}

	if result == "" {
		t.Error("Expected non-empty result from hostname builtin")
	}

	// Test non-existing builtin
	_, err = CallBuiltin("non_existent_function", nil)
	if err == nil {
		t.Error("Expected error for non-existent builtin")
	}
}

func TestIsBuiltin(t *testing.T) {
	// Test existing builtins
	builtins := []string{
		"hostname", "pwd", "env", "file exists", "now.format",
		"start progress", "update progress", "finish progress",
		"start timer", "stop timer", "show elapsed time",
		"compose_cmd", "docker compose command", "docker compose status", "current git branch",
	}

	for _, builtin := range builtins {
		if !IsBuiltin(builtin) {
			t.Errorf("Expected %s to be recognized as builtin", builtin)
		}
	}

	// Test non-existing builtin
	if IsBuiltin("non_existent_function") {
		t.Error("Expected non_existent_function to not be recognized as builtin")
	}
}

func TestGetCurrentGitCommit(t *testing.T) {
	// This test might fail in environments without git or outside a git repo
	// So we'll make it more lenient
	result, err := getCurrentGitCommit(nil)

	// If we're in a git repo, should get a commit hash
	if err == nil {
		if len(result) != 40 { // Full SHA-1 hash length
			t.Errorf("Expected 40-character commit hash, got %d characters: %s", len(result), result)
		}
	}

	// Test short version
	result, err = getCurrentGitCommit(nil, "short")
	if err == nil {
		if len(result) != 7 { // Short hash length
			t.Errorf("Expected 7-character short commit hash, got %d characters: %s", len(result), result)
		}
	}

	// Note: We don't fail the test if git is not available or we're not in a git repo
	// This makes the test more robust in different environments
}

func TestGetCurrentGitBranch(t *testing.T) {
	// This test might fail in environments without git or outside a git repo
	// So we'll make it more lenient
	result, err := getCurrentGitBranch(nil)

	// If we're in a git repo, should get a branch name
	if err == nil {
		if result == "" {
			t.Error("Expected non-empty branch name")
		}
		// Branch names should not contain newlines
		if strings.Contains(result, "\n") {
			t.Errorf("Branch name should not contain newlines: %q", result)
		}
	}

	// Note: We don't fail the test if git is not available or we're not in a git repo
	// This makes the test more robust in different environments
}

func TestProgressFunctions(t *testing.T) {
	// Clear any existing progress states
	stateMutex.Lock()
	progressStates = make(map[string]*ProgressState)
	stateMutex.Unlock()

	// Test start progress
	result, err := startProgress(nil, "Starting task")
	if err != nil {
		t.Fatalf("startProgress() failed: %v", err)
	}

	expected := "📋 Starting task"
	if result != expected {
		t.Errorf("Expected %q, got %q", expected, result)
	}

	// Test start progress with custom name
	result, err = startProgress(nil, "Custom task", "custom")
	if err != nil {
		t.Fatalf("startProgress() with custom name failed: %v", err)
	}

	expected = "📋 Custom task"
	if result != expected {
		t.Errorf("Expected %q, got %q", expected, result)
	}

	// Test update progress
	result, err = updateProgress(nil, "50", "Halfway done")
	if err != nil {
		t.Fatalf("updateProgress() failed: %v", err)
	}

	if !strings.Contains(result, "📋 Halfway done") {
		t.Errorf("Expected result to contain progress message, got %q", result)
	}
	if !strings.Contains(result, "(50%)") {
		t.Errorf("Expected result to contain percentage, got %q", result)
	}
	if !strings.Contains(result, "[") {
		t.Errorf("Expected result to contain progress bar, got %q", result)
	}

	// Test update progress with custom name
	result, err = updateProgress(nil, "75", "Almost done", "custom")
	if err != nil {
		t.Fatalf("updateProgress() with custom name failed: %v", err)
	}

	if !strings.Contains(result, "📋 Almost done") {
		t.Errorf("Expected result to contain progress message, got %q", result)
	}
	if !strings.Contains(result, "(75%)") {
		t.Errorf("Expected result to contain percentage, got %q", result)
	}

	// Test finish progress
	result, err = finishProgress(nil, "Task completed")
	if err != nil {
		t.Fatalf("finishProgress() failed: %v", err)
	}

	if !strings.Contains(result, "✅  Task completed") {
		t.Errorf("Expected result to contain completion message, got %q", result)
	}
	if !strings.Contains(result, "(completed in") {
		t.Errorf("Expected result to contain elapsed time, got %q", result)
	}

	// Test finish progress with custom name
	result, err = finishProgress(nil, "Custom task completed", "custom")
	if err != nil {
		t.Fatalf("finishProgress() with custom name failed: %v", err)
	}

	if !strings.Contains(result, "✅  Custom task completed") {
		t.Errorf("Expected result to contain completion message, got %q", result)
	}

	// Test error cases
	_, err = startProgress(nil)
	if err == nil {
		t.Error("Expected error when no message provided to startProgress")
	}

	_, err = updateProgress(nil, "50")
	if err == nil {
		t.Error("Expected error when no message provided to updateProgress")
	}

	_, err = updateProgress(nil, "invalid", "message")
	if err == nil {
		t.Error("Expected error when invalid percentage provided to updateProgress")
	}

	_, err = updateProgress(nil, "150", "message")
	if err == nil {
		t.Error("Expected error when percentage > 100 provided to updateProgress")
	}

	_, err = finishProgress(nil)
	if err == nil {
		t.Error("Expected error when no message provided to finishProgress")
	}

	_, err = updateProgress(nil, "50", "message", "nonexistent")
	if err == nil {
		t.Error("Expected error when updating non-existent progress")
	}

	_, err = finishProgress(nil, "message", "nonexistent")
	if err == nil {
		t.Error("Expected error when finishing non-existent progress")
	}
}

func TestTimerFunctions(t *testing.T) {
	// Clear any existing timer states
	stateMutex.Lock()
	timerStates = make(map[string]*TimerState)
	stateMutex.Unlock()

	// Test start timer
	result, err := startTimer(nil, "test_timer")
	if err != nil {
		t.Fatalf("startTimer() failed: %v", err)
	}

	expected := "⏱️  Started timer 'test_timer'"
	if result != expected {
		t.Errorf("Expected %q, got %q", expected, result)
	}

	// Test show elapsed time for running timer
	result, err = showElapsedTime(nil, "test_timer")
	if err != nil {
		t.Fatalf("showElapsedTime() for running timer failed: %v", err)
	}

	if !strings.Contains(result, "⏱️  Timer 'test_timer' (running):") {
		t.Errorf("Expected result to contain running timer info, got %q", result)
	}

	// Wait a bit to ensure measurable elapsed time
	time.Sleep(10 * time.Millisecond)

	// Test stop timer
	result, err = stopTimer(nil, "test_timer")
	if err != nil {
		t.Fatalf("stopTimer() failed: %v", err)
	}

	if !strings.Contains(result, "⏹️  Stopped timer 'test_timer'") {
		t.Errorf("Expected result to contain stopped timer info, got %q", result)
	}
	if !strings.Contains(result, "(elapsed:") {
		t.Errorf("Expected result to contain elapsed time, got %q", result)
	}

	// Test show elapsed time for stopped timer
	result, err = showElapsedTime(nil, "test_timer")
	if err != nil {
		t.Fatalf("showElapsedTime() for stopped timer failed: %v", err)
	}

	if !strings.Contains(result, "⏱️  Timer 'test_timer' (stopped):") {
		t.Errorf("Expected result to contain stopped timer info, got %q", result)
	}

	// Test error cases
	_, err = startTimer(nil)
	if err == nil {
		t.Error("Expected error when no timer name provided to startTimer")
	}

	// Try to start the same timer again while it's stopped (should work)
	_, err = startTimer(nil, "test_timer")
	if err != nil {
		t.Errorf("Expected to be able to restart stopped timer, got error: %v", err)
	}

	// Now try to start it again while it's running (should fail)
	_, err = startTimer(nil, "test_timer")
	if err == nil {
		t.Error("Expected error when starting already running timer")
	}

	_, err = stopTimer(nil)
	if err == nil {
		t.Error("Expected error when no timer name provided to stopTimer")
	}

	_, err = stopTimer(nil, "nonexistent")
	if err == nil {
		t.Error("Expected error when stopping non-existent timer")
	}

	// Stop the timer again (should work since we restarted it)
	_, err = stopTimer(nil, "test_timer")
	if err != nil {
		t.Errorf("Expected to be able to stop running timer, got error: %v", err)
	}

	// Now try to stop it again while it's already stopped (should fail)
	_, err = stopTimer(nil, "test_timer")
	if err == nil {
		t.Error("Expected error when stopping already stopped timer")
	}

	_, err = showElapsedTime(nil)
	if err == nil {
		t.Error("Expected error when no timer name provided to showElapsedTime")
	}

	_, err = showElapsedTime(nil, "nonexistent")
	if err == nil {
		t.Error("Expected error when showing elapsed time for non-existent timer")
	}
}

func TestProgressBar(t *testing.T) {
	tests := []struct {
		expected   string
		percentage int
	}{
		{percentage: 0, expected: "[░░░░░░░░░░░░░░░░░░░░]"},
		{percentage: 25, expected: "[█████░░░░░░░░░░░░░░░]"},
		{percentage: 50, expected: "[██████████░░░░░░░░░░]"},
		{percentage: 75, expected: "[███████████████░░░░░]"},
		{percentage: 100, expected: "[████████████████████]"},
	}

	for _, test := range tests {
		result := createProgressBar(test.percentage)
		if result != test.expected {
			t.Errorf("For percentage %d, expected %q, got %q", test.percentage, test.expected, result)
		}
	}
}

func TestDetectDockerComposeCommand(t *testing.T) {
	// This test will check if the detection logic works
	// Note: The actual result depends on what's installed on the system
	cmd, err := detectDockerComposeCommand()
	if err != nil {
		// If neither docker compose nor docker-compose is available, that's fine for testing
		// We just want to make sure the function handles this case properly
		if !strings.Contains(err.Error(), "neither 'docker compose' nor 'docker-compose' is available") {
			t.Errorf("Unexpected error message: %v", err)
		}
		return
	}

	// If we get a command, it should be one of the expected forms
	if len(cmd) == 0 {
		t.Error("Expected non-empty command slice")
		return
	}

	// Should be either ["docker", "compose"] or ["docker-compose"]
	switch {
	case len(cmd) == 2:
		if cmd[0] != "docker" || cmd[1] != "compose" {
			t.Errorf("Expected [docker, compose], got %v", cmd)
		}
	case len(cmd) == 1:
		if cmd[0] != "docker-compose" {
			t.Errorf("Expected [docker-compose], got %v", cmd)
		}
	default:
		t.Errorf("Unexpected command format: %v", cmd)
	}
}

func TestGetDockerComposeCommand(t *testing.T) {
	result, err := getDockerComposeCommand(nil)
	if err != nil {
		if !strings.Contains(err.Error(), "neither 'docker compose' nor 'docker-compose' is available") {
			t.Errorf("Unexpected error message: %v", err)
		}
		return
	}

	if result != "docker compose" && result != "docker-compose" {
		t.Errorf("Expected detected compose command, got %q", result)
	}
}

func TestGetDockerComposeCommandRejectsArgs(t *testing.T) {
	_, err := getDockerComposeCommand(nil, "unexpected")
	if err == nil {
		t.Fatal("Expected error when arguments are provided")
	}

	if !strings.Contains(err.Error(), "does not accept arguments") {
		t.Errorf("Unexpected error: %v", err)
	}
}

func TestDockerComposeCommandInterpolation(t *testing.T) {
	if !IsBuiltin("docker compose command") {
		t.Fatal("docker compose command should be registered as a builtin function")
	}

	result, err := CallBuiltin("docker compose command", nil)
	if err != nil {
		if !strings.Contains(err.Error(), "neither 'docker compose' nor 'docker-compose' is available") {
			t.Fatalf("Unexpected error: %v", err)
		}
		return
	}

	if result != "docker compose" && result != "docker-compose" {
		t.Errorf("Expected detected compose command, got %q", result)
	}
}

func TestComposeCmdAliasInterpolation(t *testing.T) {
	if !IsBuiltin("compose_cmd") {
		t.Fatal("compose_cmd should be registered as a builtin function")
	}

	aliasResult, aliasErr := CallBuiltin("compose_cmd", nil)
	canonicalResult, canonicalErr := CallBuiltin("docker compose command", nil)

	if aliasErr != nil || canonicalErr != nil {
		if aliasErr == nil || canonicalErr == nil {
			t.Fatalf("Expected alias and canonical builtins to agree on availability, got aliasErr=%v canonicalErr=%v", aliasErr, canonicalErr)
		}
		if aliasErr.Error() != canonicalErr.Error() {
			t.Fatalf("Expected alias and canonical builtins to return the same error, got aliasErr=%v canonicalErr=%v", aliasErr, canonicalErr)
		}
		return
	}

	if aliasResult != canonicalResult {
		t.Fatalf("Expected alias result %q to match canonical result %q", aliasResult, canonicalResult)
	}
}

func TestIsCommandAvailable(t *testing.T) {
	// Test with a command that should always be available on Unix systems
	if !isCommandAvailable("ls") && !isCommandAvailable("dir") {
		t.Error("Expected either 'ls' or 'dir' to be available")
	}

	// Test with a command that should not exist
	if isCommandAvailable("this_command_definitely_does_not_exist_12345") {
		t.Error("Expected non-existent command to return false")
	}
}

func TestCheckDockerComposeStatus(t *testing.T) {
	// Test with current directory (should work even if no compose project exists)
	result, err := checkDockerComposeStatus(nil)
	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}

	// If docker compose is available, we should get a valid status
	validStatuses := []string{"down", "usable", "unusable", "partial", "unavailable", "error"}
	found := slices.Contains(validStatuses, result)

	if !found {
		t.Errorf("Expected one of %v, got %s", validStatuses, result)
	}
}

func TestCheckDockerComposeStatusWithPath(t *testing.T) {
	// Test with a non-existent directory
	result, err := checkDockerComposeStatus(nil, "/non/existent/directory")
	if err != nil {
		// Should only error when compose is available and the directory change fails.
		if !strings.Contains(err.Error(), "failed to change to project directory") {
			t.Errorf("Unexpected error: %v", err)
		}
		return
	}

	// If no error, should be a valid status
	validStatuses := []string{"down", "usable", "unusable", "partial", "unavailable", "error"}
	found := slices.Contains(validStatuses, result)

	if !found {
		t.Errorf("Expected one of %v, got %s", validStatuses, result)
	}
}

func TestDockerComposeStatusInterpolation(t *testing.T) {
	// Test that the builtin function works correctly in interpolation context
	// This tests the exact scenario from our example

	// First verify the function is registered as a builtin
	if !IsBuiltin("docker compose status") {
		t.Error("docker compose status should be registered as a builtin function")
	}

	// Test calling it directly
	result, err := CallBuiltin("docker compose status", nil)
	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}

	// If no error, should be a valid status
	validStatuses := []string{"down", "usable", "unusable", "partial", "unavailable", "error"}
	found := slices.Contains(validStatuses, result)

	if !found {
		t.Errorf("Expected one of %v, got %s", validStatuses, result)
	}
}
