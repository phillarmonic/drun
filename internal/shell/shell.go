package shell

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Result represents the result of a shell command execution
type Result struct {
	Command  string        // The command that was executed
	Stdout   string        // Standard output
	Stderr   string        // Standard error
	ExitCode int           // Exit code of the command
	Duration time.Duration // How long the command took
	Success  bool          // Whether the command succeeded (exit code 0)
}

// Options configures shell command execution
type Options struct {
	Context       context.Context   // Parent context; cancellation stops the child process group
	Output        io.Writer         // Where to stream output (if StreamOutput is true)
	Environment   map[string]string // Additional environment variables
	WorkingDir    string            // Working directory for the command
	Shell         string            // Shell to use (default: /bin/sh)
	Timeout       time.Duration     // Command timeout (0 = no timeout)
	CaptureOutput bool              // Whether to capture stdout/stderr
	StreamOutput  bool              // Whether to stream output in real-time
	IgnoreErrors  bool              // Whether to ignore non-zero exit codes
	Attached      bool              // Whether to keep stdin attached and allocate a TTY when possible
	Sudo          bool              // Escalate this command through sudo instead of running as the caller
}

// DefaultOptions returns sensible default options
func DefaultOptions() *Options {
	return &Options{
		WorkingDir:    "",
		Environment:   make(map[string]string, 8), // Pre-allocate for typical env var count
		Timeout:       0,                          // No timeout - allow tasks to run as long as necessary
		CaptureOutput: true,
		StreamOutput:  false,
		Output:        os.Stdout,
		Shell:         defaultShell(),
		IgnoreErrors:  false,
		Attached:      false,
		Sudo:          false,
	}
}

// defaultShell returns the shell drun uses when a project does not configure one.
func defaultShell() string {
	switch runtime.GOOS {
	case "darwin":
		return "/bin/zsh"
	case "linux":
		return "/bin/bash"
	case "windows":
		if gitBash := detectGitBash(); gitBash != "" {
			return gitBash
		}
		if pwsh, err := exec.LookPath("pwsh.exe"); err == nil {
			return pwsh
		}
		return "powershell.exe"
	default:
		return "/bin/sh"
	}
}

// DefaultShell returns the shell drun uses when a project does not configure
// one. It is exported so other packages (e.g. builtins) can report the active
// shell to drun scripts.
func DefaultShell() string {
	return defaultShell()
}

// Name returns the friendly family name of a shell path, without directory or
// ".exe" suffix and lower-cased (e.g. "bash", "zsh", "pwsh", "powershell",
// "cmd"). It lets drun scripts branch on the active shell via the {shell}
// builtin.
func Name(shellPath string) string {
	if shellPath == "" {
		return ""
	}
	base := strings.ToLower(shellBase(shellPath))
	return strings.TrimSuffix(base, ".exe")
}

// shellBase returns the final path component of a shell path, splitting on
// both "/" and "\". Shell paths (e.g. Windows paths detected via config) can
// use either separator regardless of the host OS running drun/tests, so this
// must not rely on filepath.Base, which only recognizes the host OS separator.
func shellBase(shellPath string) string {
	shellPath = strings.ReplaceAll(shellPath, "\\", "/")
	return path.Base(shellPath)
}

// IsPOSIXShell reports whether the given shell path refers to a POSIX-style
// shell (bash, sh, zsh, fish, ...) as opposed to Windows PowerShell or cmd.exe.
// POSIX shells treat the backslash as an escape character, so paths interpolated
// into commands must use forward slashes.
func IsPOSIXShell(shellPath string) bool {
	return !isWindowsPowerShell(shellPath) && !isWindowsCmd(shellPath)
}

// NormalizePath rewrites a filesystem path so it is safe to interpolate into a
// command executed by the active shell. For POSIX shells backslashes become
// forward slashes (otherwise the shell would treat them as escapes); for
// Windows shells forward slashes become backslashes. Trailing separators are
// trimmed (except for a lone root or drive root) so a path never leaves a
// dangling separator before the next command argument.
func NormalizePath(path string, posix bool) string {
	if path == "" {
		return path
	}

	sep := "\\"
	if posix {
		path = strings.ReplaceAll(path, "\\", "/")
		sep = "/"
	} else {
		path = strings.ReplaceAll(path, "/", "\\")
	}

	for len(path) > 1 && strings.HasSuffix(path, sep) {
		trimmed := path[:len(path)-1]
		// Preserve drive roots ("C:\" or "C:/") and other separators that are
		// meaningful roots.
		if strings.HasSuffix(trimmed, ":") {
			break
		}
		path = trimmed
	}

	return path
}

// isWindowsPowerShell reports whether the shell path refers to Windows
// PowerShell or PowerShell Core, which need different flags than POSIX shells.
func isWindowsPowerShell(shellPath string) bool {
	base := strings.ToLower(shellBase(shellPath))
	base = strings.TrimSuffix(base, ".exe")
	return base == "powershell" || base == "pwsh"
}

// isWindowsCmd reports whether the shell path refers to cmd.exe.
func isWindowsCmd(shellPath string) bool {
	base := strings.ToLower(shellBase(shellPath))
	return base == "cmd.exe" || base == "cmd"
}

// shellCommandArgs returns the argument list that makes the given shell run a
// single command string.
func shellCommandArgs(shellPath, command string) []string {
	switch {
	case isWindowsPowerShell(shellPath):
		return []string{"-NoProfile", "-NonInteractive", "-Command", command}
	case isWindowsCmd(shellPath):
		return []string{"/c", command}
	default:
		return []string{"-c", command}
	}
}

// detectGitBash locates a Git for Windows bash.exe. It deliberately ignores
// %SystemRoot%\System32\bash.exe, which is the WSL launcher: WSL runs a Linux
// distribution with its own PATH, so Windows executables drun detected (go,
// docker, ...) are not reachable from there.
func detectGitBash() string {
	for _, candidate := range gitBashCandidates() {
		if isExecutableFile(candidate) {
			return candidate
		}
	}

	if bashPath, err := exec.LookPath("bash.exe"); err == nil && !isWindowsSystemPath(bashPath) {
		return bashPath
	}

	return ""
}

func gitBashCandidates() []string {
	var roots []string
	if gitExe, err := exec.LookPath("git.exe"); err == nil && !isWindowsSystemPath(gitExe) {
		// <root>\cmd\git.exe or <root>\bin\git.exe
		roots = append(roots, filepath.Dir(filepath.Dir(gitExe)))
	}
	for _, env := range []string{"ProgramFiles", "ProgramW6432", "ProgramFiles(x86)", "LOCALAPPDATA"} {
		if base := os.Getenv(env); base != "" {
			roots = append(roots, filepath.Join(base, "Git"))
		}
	}
	roots = append(roots, `C:\Program Files\Git`, `C:\Program Files (x86)\Git`)

	candidates := make([]string, 0, len(roots)*2)
	for _, root := range roots {
		candidates = append(candidates,
			filepath.Join(root, "bin", "bash.exe"),
			filepath.Join(root, "usr", "bin", "bash.exe"),
		)
	}
	return candidates
}

func isExecutableFile(path string) bool {
	if path == "" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// isWindowsSystemPath reports whether the path lives under %SystemRoot%.
func isWindowsSystemPath(path string) bool {
	systemRoot := os.Getenv("SystemRoot")
	if systemRoot == "" {
		systemRoot = `C:\Windows`
	}
	rel, err := filepath.Rel(systemRoot, path)
	if err != nil {
		return false
	}
	return !strings.HasPrefix(rel, "..")
}

// Execute runs a shell command with the given options
func Execute(command string, opts *Options) (*Result, error) {
	if opts == nil {
		opts = DefaultOptions()
	}

	start := time.Now()

	// Derive the command context from the caller's context so an interrupt (or a
	// cancelled run) stops the child, then layer the command timeout on top of it
	// when one was requested.
	parent := context.Background()
	if opts.Context != nil {
		parent = opts.Context
	}

	var ctx context.Context
	var cancel context.CancelFunc

	if opts.Timeout > 0 {
		ctx, cancel = context.WithTimeout(parent, opts.Timeout)
	} else {
		ctx, cancel = context.WithCancel(parent)
	}
	defer cancel()

	// Create the command
	cmd := buildCommand(ctx, command, opts)

	// A plain (non-attached) child runs in its own process group so a cancelled
	// context can kill the whole tree instead of leaving grandchildren behind.
	// An attached child stays in the terminal's foreground group, because moving
	// it to a background group would make its stdin reads stop with SIGTTIN.
	if !opts.Attached {
		configureProcessGroup(cmd)
	}

	// Explicitly set stdin to nil to prevent commands from hanging waiting for input
	// This is important for non-interactive command execution.
	if opts.Attached {
		cmd.Stdin = os.Stdin
	} else {
		cmd.Stdin = nil
	}

	// Set working directory
	if opts.WorkingDir != "" {
		cmd.Dir = opts.WorkingDir
	}

	// Set environment variables
	if len(opts.Environment) > 0 {
		env := os.Environ()
		for key, value := range opts.Environment {
			env = append(env, fmt.Sprintf("%s=%s", key, value))
		}
		cmd.Env = env
	}

	result := &Result{
		Command: command,
	}

	var stdoutPipe, stderrPipe io.ReadCloser
	if opts.CaptureOutput {
		var err error
		stdoutPipe, err = cmd.StdoutPipe()
		if err != nil {
			return nil, fmt.Errorf("failed to create stdout pipe: %w", err)
		}

		stderrPipe, err = cmd.StderrPipe()
		if err != nil {
			return nil, fmt.Errorf("failed to create stderr pipe: %w", err)
		}
	} else if opts.StreamOutput && opts.Output != nil {
		cmd.Stdout = opts.Output
		cmd.Stderr = opts.Output
	}

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("failed to start command: %w", err)
	}

	stopForward := forwardSignals(cmd)
	defer stopForward()

	if opts.CaptureOutput {
		var stdoutBuf, stderrBuf bytes.Buffer

		stdoutDone := make(chan error, 1)
		stderrDone := make(chan error, 1)

		var stdoutWriter io.Writer = &stdoutBuf
		var stderrWriter io.Writer = &stderrBuf

		if opts.StreamOutput && opts.Output != nil {
			stdoutWriter = io.MultiWriter(opts.Output, &stdoutBuf)
			stderrWriter = io.MultiWriter(opts.Output, &stderrBuf)
		}

		go func() {
			_, err := io.Copy(stdoutWriter, stdoutPipe)
			stdoutDone <- err
		}()

		go func() {
			_, err := io.Copy(stderrWriter, stderrPipe)
			stderrDone <- err
		}()

		// Finish reading pipes before Wait(). Per os/exec.Cmd.StdoutPipe, Wait
		// closes the pipe after the command exits; calling Wait before io.Copy
		// completes races and can yield "read |0: file already closed".
		stdoutErr := <-stdoutDone
		stderrErr := <-stderrDone
		err := cmd.Wait()

		if stdoutErr != nil && !errors.Is(stdoutErr, io.EOF) {
			return nil, fmt.Errorf("failed reading stdout: %w", stdoutErr)
		}
		if stderrErr != nil && !errors.Is(stderrErr, io.EOF) {
			return nil, fmt.Errorf("failed reading stderr: %w", stderrErr)
		}

		result.Stdout = strings.TrimRight(stdoutBuf.String(), "\r\n")
		result.Stderr = strings.TrimRight(stderrBuf.String(), "\r\n")

		if err != nil {
			if exitError, ok := errors.AsType[*exec.ExitError](err); ok {
				result.ExitCode = exitError.ExitCode()
			} else {
				return nil, fmt.Errorf("command execution failed: %w", err)
			}
		}
	} else {
		if err := cmd.Wait(); err != nil {
			if exitError, ok := errors.AsType[*exec.ExitError](err); ok {
				result.ExitCode = exitError.ExitCode()
			} else {
				return nil, fmt.Errorf("command execution failed: %w", err)
			}
		}
	}

	result.Duration = time.Since(start)
	result.Success = result.ExitCode == 0

	// Check if we should treat this as an error
	if !result.Success && !opts.IgnoreErrors {
		// A deadline kill reaches us as a bare exit error, so name the limit the
		// caller asked for instead of reporting a signal-shaped exit code.
		if opts.Timeout > 0 && errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return result, fmt.Errorf("command timed out after %s", opts.Timeout)
		}
		// A cancelled parent context means the run was interrupted, not that the
		// command failed on its own; name the interruption so the caller reports
		// the signal status instead of a bogus exit code.
		if opts.Context != nil && opts.Context.Err() != nil {
			return result, fmt.Errorf("command interrupted: %w", opts.Context.Err())
		}
		// sudo refusing to escalate is a policy failure, not a command failure:
		// name the missing permission instead of sudo's own exit code.
		if opts.Sudo && isSudoAuthFailure(result) {
			return result, errors.New(sudoRemedy(opts.Attached))
		}
		return result, fmt.Errorf("command failed with exit code %d%s", result.ExitCode, formatFailureOutput(result))
	}

	return result, nil
}

func formatFailureOutput(result *Result) string {
	stdout := strings.TrimSpace(result.Stdout)
	stderr := strings.TrimSpace(result.Stderr)

	switch {
	case stdout != "" && stderr != "":
		return fmt.Sprintf(" (stdout: %s; stderr: %s)", stdout, stderr)
	case stderr != "":
		return ": " + stderr
	case stdout != "":
		return ": " + stdout
	default:
		return ""
	}
}

func buildCommand(ctx context.Context, command string, opts *Options) *exec.Cmd {
	argv := shellArgv(command, opts)
	if opts.Attached {
		return createTTYCommand(ctx, argv)
	}

	// #nosec G204 -- task execution intentionally invokes the configured shell with a user-authored command.
	return exec.CommandContext(ctx, argv[0], argv[1:]...)
}

// shellArgv builds the argument vector for one command. sudo wraps the shell
// rather than the command string, so an escalated command keeps exactly the
// shell and quoting the task declared. A non-attached child has no terminal for
// a password prompt, so sudo runs with -n and fails fast instead of blocking on
// input nobody can provide.
func shellArgv(command string, opts *Options) []string {
	shellPath := opts.Shell
	argv := append([]string{shellPath}, shellCommandArgs(shellPath, command)...)
	if !opts.Sudo {
		return argv
	}
	if opts.Attached {
		return append([]string{"sudo"}, argv...)
	}
	return append([]string{"sudo", "-n"}, argv...)
}

func createTTYCommand(ctx context.Context, argv []string) *exec.Cmd {
	switch runtime.GOOS {
	case "darwin":
		// #nosec G204 -- interactive task execution intentionally invokes the selected shell command in a TTY.
		return exec.CommandContext(ctx, "script", append([]string{"-q", "/dev/null"}, argv...)...)
	case "linux":
		// #nosec G204 -- interactive task execution intentionally invokes the selected shell command in a TTY.
		return exec.CommandContext(ctx, "script", "-q", "-e", "-c", quoteArgv(argv), "/dev/null")
	default:
		// #nosec G204 -- interactive task execution intentionally invokes the selected shell command in a TTY.
		return exec.CommandContext(ctx, argv[0], argv[1:]...)
	}
}

// quoteArgv renders an argument vector as the single command string that the
// systems whose script(1) takes one argument want.
func quoteArgv(argv []string) string {
	quoted := make([]string, 0, len(argv))
	for _, arg := range argv {
		if strings.ContainsAny(arg, " \t\n\"'\\") {
			quoted = append(quoted, fmt.Sprintf("%q", arg))
			continue
		}
		quoted = append(quoted, arg)
	}
	return strings.Join(quoted, " ")
}

// isSudoAuthFailure reports whether sudo itself refused the escalation, as
// opposed to the elevated command running and failing on its own.
func isSudoAuthFailure(result *Result) bool {
	if result == nil {
		return false
	}
	stderr := strings.ToLower(result.Stderr)
	if !strings.Contains(stderr, "sudo:") {
		return false
	}
	return strings.Contains(stderr, "password") ||
		strings.Contains(stderr, "askpass") ||
		strings.Contains(stderr, "terminal is required")
}

// sudoRemedy names the ways an escalation can be made answerable.
func sudoRemedy(attached bool) string {
	if attached {
		return "sudo could not escalate: the password prompt was declined or no passwordless rule matched"
	}
	return "sudo needs a password, but this run has no terminal: add the 'attached' modifier so sudo can prompt, or grant passwordless sudo for this command"
}

// ExecuteSimple runs a command with default options and returns just the output
func ExecuteSimple(command string) (string, error) {
	result, err := Execute(command, DefaultOptions())
	if err != nil {
		return "", err
	}
	return result.Stdout, nil
}

// ExecuteWithOutput runs a command and streams output to the given writer
func ExecuteWithOutput(command string, output io.Writer) (*Result, error) {
	opts := DefaultOptions()
	opts.StreamOutput = true
	opts.Output = output
	return Execute(command, opts)
}
