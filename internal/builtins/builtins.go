package builtins

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/phillarmonic/drun/v2/internal/shell"
)

// Context provides access to execution context for builtins
type Context interface {
	GetProjectName() string
	GetSecretsManager() SecretsManager
	IsDryRun() bool
}

// SecretsManager provides access to secrets
type SecretsManager interface {
	Get(namespace, key string) (string, error)
	Set(namespace, key, value string) error
	Exists(namespace, key string) (bool, error)
}

// BuiltinFunction represents a built-in function with optional context
type BuiltinFunction func(ctx Context, args ...string) (string, error)

// ProgressState holds the state of a progress indicator
type ProgressState struct {
	StartTime  time.Time
	Name       string
	Message    string
	Percentage int
	IsActive   bool
}

// TimerState holds the state of a timer
type TimerState struct {
	StartTime time.Time
	EndTime   *time.Time
	Name      string
	IsRunning bool
}

// Global state for progress and timers
var (
	progressStates = make(map[string]*ProgressState)
	timerStates    = make(map[string]*TimerState)
	stateMutex     sync.RWMutex
)

// Registry holds all built-in functions
var Registry = map[string]BuiltinFunction{
	"current git commit":     getCurrentGitCommit,
	"current git branch":     getCurrentGitBranch,
	"now.format":             formatCurrentTime,
	"now":                    getNowEpochSeconds,
	"file exists":            checkFileExists,
	"dir exists":             checkDirExists,
	"env":                    getEnvironmentVariable,
	"pwd":                    getCurrentDirectory,
	"hostname":               getHostname,
	"os":                     getOperatingSystem,
	"arch":                   getArchitecture,
	"shell":                  getActiveShell,
	"start progress":         startProgress,
	"update progress":        updateProgress,
	"finish progress":        finishProgress,
	"start timer":            startTimer,
	"stop timer":             stopTimer,
	"show elapsed time":      showElapsedTime,
	"compose_cmd":            getDockerComposeCommand,
	"docker compose command": getDockerComposeCommand,
	"docker compose status":  checkDockerComposeStatus,
	"secret":                 getSecret,
	"available tasks":        getAvailableTasks,
	"dns_resolve":            getDNSResolve,
	"dns_check":              getDNSCheck,
	"dns_validate":           getDNSValidate,
}

// getAvailableTasks returns the user-defined task names in declaration order.
// The engine supplies task names through an optional context capability so the
// builtins package does not need to depend on the task domain.
func getAvailableTasks(ctx Context, args ...string) (string, error) {
	provider, ok := ctx.(interface {
		GetTaskNames() []string
	})
	if !ok {
		return "", errors.New("available tasks requires task listing support")
	}

	separator := ", "
	if len(args) == 1 {
		separator = strings.NewReplacer(
			`\n`, "\n",
			`\r`, "\r",
			`\t`, "\t",
		).Replace(args[0])
	}

	omitted := make(map[string]struct{}, max(0, len(args)-1))
	for index := 1; index < len(args); index++ {
		omitted[args[index]] = struct{}{}
	}

	names := provider.GetTaskNames()
	filtered := make([]string, 0, len(names))
	for _, name := range names {
		if _, omit := omitted[name]; !omit {
			filtered = append(filtered, name)
		}
	}

	return strings.Join(filtered, separator), nil
}

// getCurrentGitCommit returns the current git commit hash
func getCurrentGitCommit(ctx Context, args ...string) (string, error) {
	cmd := exec.Command("git", "rev-parse", "HEAD")
	output, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("failed to get git commit: %w", err)
	}

	commit := strings.TrimSpace(string(output))

	// If args provided, return short version
	if len(args) > 0 && args[0] == "short" {
		if len(commit) > 7 {
			return commit[:7], nil
		}
	}

	return commit, nil
}

// getCurrentGitBranch returns the current git branch name
func getCurrentGitBranch(ctx Context, args ...string) (string, error) {
	cmd := exec.Command("git", "rev-parse", "--abbrev-ref", "HEAD")
	output, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("failed to get git branch: %w", err)
	}

	branch := strings.TrimSpace(string(output))
	return branch, nil
}

// formatCurrentTime formats the current time
func formatCurrentTime(ctx Context, args ...string) (string, error) {
	now := time.Now()

	// Default format if no args
	format := "2006-01-02 15:04:05"
	if len(args) > 0 {
		format = args[0]
	}

	return now.Format(format), nil
}

// getNowEpochSeconds returns the current Unix time in seconds. Capturing it at
// two points (`capture start from now` ... `capture end from now`) yields
// timestamps whose difference is the elapsed time in seconds.
func getNowEpochSeconds(ctx Context, args ...string) (string, error) {
	return strconv.FormatInt(time.Now().Unix(), 10), nil
}

// checkFileExists checks if a file exists
func checkFileExists(ctx Context, args ...string) (string, error) {
	if len(args) == 0 {
		return "false", errors.New("file path required")
	}

	path := args[0]
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return "false", nil
	} else if err != nil {
		return "false", err
	}

	return "true", nil
}

// checkDirExists checks if a directory exists
func checkDirExists(ctx Context, args ...string) (string, error) {
	if len(args) == 0 {
		return "false", errors.New("directory path required")
	}

	path := args[0]
	info, err := os.Stat(path)
	if os.IsNotExist(err) {
		return "false", nil
	} else if err != nil {
		return "false", err
	}

	if info.IsDir() {
		return "true", nil
	}

	return "false", nil
}

// getEnvironmentVariable gets an environment variable
func getEnvironmentVariable(ctx Context, args ...string) (string, error) {
	if len(args) == 0 {
		return "", errors.New("environment variable name required")
	}

	name := args[0]
	value := os.Getenv(name)

	// Return default value if provided and env var is empty
	if value == "" && len(args) > 1 {
		return args[1], nil
	}

	return value, nil
}

// getCurrentDirectory returns the current working directory
func getCurrentDirectory(ctx Context, args ...string) (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("failed to get current directory: %w", err)
	}

	// If args provided, return just the basename
	if len(args) > 0 && args[0] == "basename" {
		return filepath.Base(dir), nil
	}

	return dir, nil
}

// getHostname returns the system hostname
func getHostname(ctx Context, args ...string) (string, error) {
	hostname, err := os.Hostname()
	if err != nil {
		return "", fmt.Errorf("failed to get hostname: %w", err)
	}

	return hostname, nil
}

// getOperatingSystem returns the current operating system (runtime.GOOS), e.g.
// "windows", "linux" or "darwin". It lets drun scripts branch on the platform.
func getOperatingSystem(ctx Context, args ...string) (string, error) {
	return runtime.GOOS, nil
}

// getArchitecture returns the architecture the xdrun binary was built for
// (runtime.GOARCH), e.g. "amd64", "arm64" or "386". It lets drun scripts pick a
// prebuilt artifact for the host architecture. runtime.GOARCH is already the
// normalized Go name, so no mapping is applied.
func getArchitecture(ctx Context, args ...string) (string, error) {
	return runtime.GOARCH, nil
}

// getActiveShell returns the friendly name of the shell drun uses to execute
// commands (e.g. "bash", "zsh", "pwsh", "powershell", "cmd"). When the engine
// exposes the resolved shell (honouring project shell configuration) that value
// is used; otherwise the platform default shell is reported.
func getActiveShell(ctx Context, args ...string) (string, error) {
	if provider, ok := ctx.(interface{ GetActiveShell() string }); ok {
		if name := provider.GetActiveShell(); name != "" {
			return name, nil
		}
	}
	return shell.Name(shell.DefaultShell()), nil
}

// CallBuiltin calls a built-in function by name with optional context
func CallBuiltin(name string, ctx Context, args ...string) (string, error) {
	fn, exists := Registry[name]
	if !exists {
		return "", fmt.Errorf("unknown built-in function: %s", name)
	}

	return fn(ctx, args...)
}

// CallBuiltinLegacy calls a built-in function without context (for backward compatibility)
func CallBuiltinLegacy(name string, args ...string) (string, error) {
	return CallBuiltin(name, nil, args...)
}

// IsBuiltin checks if a function name is a built-in
func IsBuiltin(name string) bool {
	_, exists := Registry[name]
	return exists
}

func getDNSResolve(ctx Context, args ...string) (string, error) {
	if len(args) != 1 {
		return "", errors.New("dns_resolve requires 1 argument (domain)")
	}

	resolver, ok := ctx.(interface {
		DNSResolve(string) (string, error)
	})
	if !ok {
		return "", errors.New("dns_resolve requires DNS resolution support")
	}

	return resolver.DNSResolve(args[0])
}

func getDNSCheck(ctx Context, args ...string) (string, error) {
	if len(args) != 2 {
		return "", errors.New("dns_check requires 2 arguments (domain, record_type)")
	}

	checker, ok := ctx.(interface {
		DNSCheck(string, string) (bool, error)
	})
	if !ok {
		return "", errors.New("dns_check requires DNS validation support")
	}

	valid, err := checker.DNSCheck(args[0], args[1])
	if err != nil {
		return "", err
	}
	if valid {
		return "success", nil
	}
	return "failed", nil
}

func getDNSValidate(ctx Context, args ...string) (string, error) {
	if len(args) != 2 {
		return "", errors.New("dns_validate requires 2 arguments (domain, expected_ip)")
	}

	validator, ok := ctx.(interface {
		DNSValidate(string, string) (bool, error)
	})
	if !ok {
		return "", errors.New("dns_validate requires DNS validation support")
	}

	valid, err := validator.DNSValidate(args[0], args[1])
	if err != nil {
		return "", err
	}
	if valid {
		return "valid", nil
	}
	return "invalid", nil
}

// startProgress starts a new progress indicator
func startProgress(ctx Context, args ...string) (string, error) {
	if len(args) == 0 {
		return "", errors.New("progress message required")
	}

	message := args[0]
	name := "default"
	if len(args) > 1 {
		name = args[1]
	}

	stateMutex.Lock()
	defer stateMutex.Unlock()

	progressStates[name] = &ProgressState{
		Name:       name,
		Message:    message,
		Percentage: 0,
		StartTime:  time.Now(),
		IsActive:   true,
	}

	return "📋 " + message, nil
}

// updateProgress updates an existing progress indicator
func updateProgress(ctx Context, args ...string) (string, error) {
	if len(args) < 2 {
		return "", errors.New("percentage and message required")
	}

	percentageStr := args[0]
	message := args[1]
	name := "default"
	if len(args) > 2 {
		name = args[2]
	}

	percentage, err := strconv.Atoi(percentageStr)
	if err != nil {
		return "", fmt.Errorf("invalid percentage: %s", percentageStr)
	}

	if percentage < 0 || percentage > 100 {
		return "", errors.New("percentage must be between 0 and 100")
	}

	stateMutex.Lock()
	defer stateMutex.Unlock()

	progress, exists := progressStates[name]
	if !exists {
		return "", fmt.Errorf("progress indicator '%s' not found", name)
	}

	if !progress.IsActive {
		return "", fmt.Errorf("progress indicator '%s' is not active", name)
	}

	progress.Percentage = percentage
	progress.Message = message

	// Create progress bar
	progressBar := createProgressBar(percentage)

	return fmt.Sprintf("📋 %s %s (%d%%)", message, progressBar, percentage), nil
}

// finishProgress completes a progress indicator
func finishProgress(ctx Context, args ...string) (string, error) {
	if len(args) == 0 {
		return "", errors.New("completion message required")
	}

	message := args[0]
	name := "default"
	if len(args) > 1 {
		name = args[1]
	}

	stateMutex.Lock()
	defer stateMutex.Unlock()

	progress, exists := progressStates[name]
	if !exists {
		return "", fmt.Errorf("progress indicator '%s' not found", name)
	}

	if !progress.IsActive {
		return "", fmt.Errorf("progress indicator '%s' is not active", name)
	}

	progress.IsActive = false
	progress.Percentage = 100
	progress.Message = message

	elapsed := time.Since(progress.StartTime)

	return fmt.Sprintf("✅  %s (completed in %v)", message, elapsed.Round(time.Millisecond)), nil
}

// startTimer starts a new timer
func startTimer(ctx Context, args ...string) (string, error) {
	if len(args) == 0 {
		return "", errors.New("timer name required")
	}

	name := args[0]

	stateMutex.Lock()
	defer stateMutex.Unlock()

	// Check if timer already exists and is running
	if timer, exists := timerStates[name]; exists && timer.IsRunning {
		return "", fmt.Errorf("timer '%s' is already running", name)
	}

	timerStates[name] = &TimerState{
		Name:      name,
		StartTime: time.Now(),
		EndTime:   nil,
		IsRunning: true,
	}

	return fmt.Sprintf("⏱️  Started timer '%s'", name), nil
}

// stopTimer stops a running timer
func stopTimer(ctx Context, args ...string) (string, error) {
	if len(args) == 0 {
		return "", errors.New("timer name required")
	}

	name := args[0]

	stateMutex.Lock()
	defer stateMutex.Unlock()

	timer, exists := timerStates[name]
	if !exists {
		return "", fmt.Errorf("timer '%s' not found", name)
	}

	if !timer.IsRunning {
		return "", fmt.Errorf("timer '%s' is not running", name)
	}

	now := time.Now()
	timer.EndTime = &now
	timer.IsRunning = false

	elapsed := now.Sub(timer.StartTime)

	return fmt.Sprintf("⏹️  Stopped timer '%s' (elapsed: %v)", name, elapsed.Round(time.Millisecond)), nil
}

// showElapsedTime shows the elapsed time for a timer
func showElapsedTime(ctx Context, args ...string) (string, error) {
	if len(args) == 0 {
		return "", errors.New("timer name required")
	}

	name := args[0]

	stateMutex.RLock()
	defer stateMutex.RUnlock()

	timer, exists := timerStates[name]
	if !exists {
		return "", fmt.Errorf("timer '%s' not found", name)
	}

	var elapsed time.Duration
	switch {
	case timer.IsRunning:
		elapsed = time.Since(timer.StartTime)
	case timer.EndTime != nil:
		elapsed = timer.EndTime.Sub(timer.StartTime)
	default:
		return "", fmt.Errorf("timer '%s' has no valid end time", name)
	}

	status := "stopped"
	if timer.IsRunning {
		status = "running"
	}

	return fmt.Sprintf("⏱️  Timer '%s' (%s): %v", name, status, elapsed.Round(time.Millisecond)), nil
}

// createProgressBar creates a visual progress bar
func createProgressBar(percentage int) string {
	const barLength = 20
	filled := (percentage * barLength) / 100

	bar := "["
	var barSb549 strings.Builder
	for i := range barLength {
		if i < filled {
			barSb549.WriteString("█")
		} else {
			barSb549.WriteString("░")
		}
	}
	bar += barSb549.String()
	bar += "]"

	return bar
}

func getDockerComposeCommand(ctx Context, args ...string) (string, error) {
	if len(args) > 0 {
		return "", errors.New("docker compose command does not accept arguments")
	}

	composeCmd, err := detectDockerComposeCommand()
	if err != nil {
		return "", err
	}

	return strings.Join(composeCmd, " "), nil
}

// checkDockerComposeStatus checks if a Docker Compose project is in a usable state
func checkDockerComposeStatus(ctx Context, args ...string) (string, error) {
	// Determine project name/path - default to current directory
	projectPath := "."
	if len(args) > 0 {
		projectPath = args[0]
	}

	// Detect which Docker Compose command to use (prioritize "docker compose")
	composeCmd, err := detectDockerComposeCommand()
	if err != nil {
		//nolint:nilerr // docker compose absence is reported as the valid "unavailable" status, not a status-check failure
		return "unavailable", nil
	}

	// Get container status for the project
	status, err := getComposeProjectStatus(composeCmd, projectPath)
	if err != nil {
		return "error", fmt.Errorf("failed to get compose status: %w", err)
	}

	return status, nil
}

// detectDockerComposeCommand detects which Docker Compose command to use
func detectDockerComposeCommand() ([]string, error) {
	// First try "docker compose" (Docker Compose V2)
	if isCommandAvailable("docker") {
		cmd := exec.Command("docker", "compose", "version")
		if err := cmd.Run(); err == nil {
			return []string{"docker", "compose"}, nil
		}
	}

	// Fallback to standalone "docker-compose" command (V1)
	if isCommandAvailable("docker-compose") {
		return []string{"docker-compose"}, nil
	}

	return nil, errors.New("neither 'docker compose' nor 'docker-compose' is available")
}

// getComposeProjectStatus gets the status of containers in a compose project
func getComposeProjectStatus(composeCmd []string, projectPath string) (string, error) {
	// Change to project directory if specified
	originalDir, err := os.Getwd()
	if err != nil {
		return "error", err
	}

	if projectPath != "." {
		if chdirErr := os.Chdir(projectPath); chdirErr != nil {
			return "error", fmt.Errorf("failed to change to project directory: %w", chdirErr)
		}
		defer func() {
			_ = os.Chdir(originalDir)
		}()
	}

	// Run "docker compose ps" to get container status.
	// Copy explicitly so appending cannot write into composeCmd's backing array.
	psCmd := slices.Concat(composeCmd, []string{"ps", "--format", "table"})
	// #nosec G204 -- compose status intentionally runs the detected docker compose command.
	cmd := exec.Command(psCmd[0], psCmd[1:]...)
	output, err := cmd.Output()
	if err != nil {
		// If ps fails, the project is likely down or not initialized
		return "down", nil
	}

	outputStr := strings.TrimSpace(string(output))
	if outputStr == "" {
		return "down", nil
	}

	// Parse the output to determine status
	lines := strings.Split(outputStr, "\n")
	if len(lines) <= 1 {
		// Only header line or empty, project is down
		return "down", nil
	}

	// Count containers by status
	var running, restarting, exited, unhealthy int
	for i := 1; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}

		// Look for status indicators in the line
		lineLower := strings.ToLower(line)
		switch {
		case strings.Contains(lineLower, "up") || strings.Contains(lineLower, "running"):
			running++
		case strings.Contains(lineLower, "restarting"):
			restarting++
		case strings.Contains(lineLower, "exited"):
			exited++
		case strings.Contains(lineLower, "unhealthy"):
			unhealthy++
		}
	}

	// Determine overall status
	totalContainers := running + restarting + exited + unhealthy
	if totalContainers == 0 {
		return "down", nil
	}

	// If any containers are restarting or unhealthy, project is unusable
	if restarting > 0 || unhealthy > 0 {
		return "unusable", nil
	}

	// If all containers are running, project is usable
	if running == totalContainers {
		return "usable", nil
	}

	// If some containers are exited but others are running, it's partially up
	if running > 0 {
		return "partial", nil
	}

	// All containers are exited
	return "down", nil
}

// isCommandAvailable checks if a command is available in PATH
func isCommandAvailable(command string) bool {
	_, err := exec.LookPath(command)
	return err == nil
}
