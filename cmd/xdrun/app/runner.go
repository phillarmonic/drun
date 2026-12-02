package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	stderrors "errors"

	"github.com/phillarmonic/drun/v2/internal/ast"
	"github.com/phillarmonic/drun/v2/internal/engine"

	"github.com/phillarmonic/drun/v2/internal/errors"
	"github.com/phillarmonic/drun/v2/internal/platform"
	"github.com/phillarmonic/drun/v2/internal/secrets"
)

// Domain: Task Execution
// This file contains logic for loading and running drun tasks

// ExecuteTask executes a drun task with the given parameters
func ExecuteTask(
	configFile string,
	listTasks bool,
	dryRun bool,
	verbose bool,
	taskModeOverride string,
	ciSummary string,
	allowUndefinedVars bool,
	allowToolVersionChanges bool,
	ignoreToolRequirements bool,
	noDrunCache bool,
	assumeYes bool,
	assumeNo bool,
	args []string,
) error {
	// --yes and --no contradict each other; refuse before doing any work.
	if assumeYes && assumeNo {
		return stderrors.New("--yes and --no cannot be used together: pass only one of them")
	}

	taskModeOverride, err := normalizeRuntimeTaskMode(taskModeOverride)
	if err != nil {
		return err
	}

	ciSummary, err = normalizeCISummary(ciSummary)
	if err != nil {
		return err
	}

	// Determine the config file to use
	actualConfigFile, err := FindConfigFile(configFile)
	if err != nil {
		return fmt.Errorf("no drun task file found: %w\n\nTo get started:\n  drun --init          # Create .drun/spec.drun", err)
	}

	// Verbose: Show we're starting
	if verbose {
		_, _ = fmt.Fprintf(os.Stdout, "📂  Loading: %s\n", actualConfigFile)
	}

	// Read the drun file
	// #nosec G304 -- task execution intentionally reads the discovered drun task file.
	content, err := os.ReadFile(actualConfigFile)
	if err != nil {
		return fmt.Errorf("failed to read drun file '%s': %w", actualConfigFile, err)
	}

	if verbose {
		_, _ = fmt.Fprintf(os.Stdout, "🔍  Parsing drun file...\n")
	}

	// Parse the drun file
	program, err := engine.ParseStringWithFilename(string(content), actualConfigFile)
	if err != nil {
		// Check if it's an enhanced error list
		if errorList, ok := stderrors.AsType[*errors.ParseErrorList](err); ok {
			fmt.Fprint(os.Stderr, errorList.FormatErrors())
			os.Exit(1)
		}
		return fmt.Errorf("failed to parse drun file '%s': %w", actualConfigFile, err)
	}

	if verbose {
		_, _ = fmt.Fprintf(os.Stdout, "✅  Parsed successfully\n")
	}

	// Initialize secrets manager using platform-appropriate backend
	secretsMgr, err := secrets.NewManager()
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "Warning: Failed to initialize secrets manager: %v\n", err)
		secretsMgr = nil
	}

	userConfig, err := loadUserConfig()
	if err != nil {
		return err
	}

	// Check whether the folder is trusted for security-sensitive operations.
	// When the program uses "open url" and the folder is not already trusted,
	// prompt the user before proceeding.
	var folderTrusted bool
	switch {
	case listTasks || dryRun:
		// Listing tasks and dry runs don't execute anything, so trust is not required.
		folderTrusted = true
	case ProgramUsesOpenURL(program):
		configDir, _ := filepath.Abs(filepath.Dir(actualConfigFile))
		trusted, isErr := IsDirTrusted(configDir)
		if isErr != nil {
			return fmt.Errorf("failed to check folder trust: %w", isErr)
		}
		if trusted {
			folderTrusted = true
		} else {
			fmt.Fprintf(os.Stderr,
				"This spec uses 'open url', which can launch programs on your machine.\n"+
					"The folder %s is not yet trusted.\n", configDir)
			if askForConfirmation("Trust this folder and continue?") {
				if trustErr := TrustDir(configDir); trustErr != nil {
					return fmt.Errorf("failed to trust folder: %w", trustErr)
				}
				folderTrusted = true
			} else {
				return stderrors.New("execution aborted: folder not trusted for 'open url'")
			}
		}
	default:
		// No open url in the program; trust is irrelevant.
		folderTrusted = true
	}

	// Create engine with secrets support. Interactive confirm/prompt
	// statements read from os.Stdin unless --yes/--no already assumed an
	// answer for every prompt.
	engineOpts := []engine.Option{
		engine.WithOutput(os.Stdout),
		engine.WithInput(os.Stdin),
		engine.WithDryRun(dryRun),
		engine.WithVerbose(verbose),
		engine.WithTaskModeOverride(taskModeOverride),
		engine.WithCISummary(ciSummary),
		engine.WithAllowToolVersionChanges(allowToolVersionChanges),
		engine.WithIgnoreToolRequirements(ignoreToolRequirements),
		engine.WithUserProvisioningSources(userConfig.ProvisioningSources),
		engine.WithSecretsManager(secretsMgr),
		engine.WithFolderTrusted(folderTrusted),
	}
	if assumeYes {
		engineOpts = append(engineOpts, engine.WithAssumeYes(true))
	} else if assumeNo {
		engineOpts = append(engineOpts, engine.WithAssumeYes(false))
	}
	eng := engine.NewEngineWithOptions(engineOpts...)
	eng.SetAllowUndefinedVars(allowUndefinedVars)

	if verbose {
		if noDrunCache {
			_, _ = fmt.Fprintf(os.Stdout, "💾 Remote include caching: disabled\n")
		} else {
			_, _ = fmt.Fprintf(os.Stdout, "💾 Remote include caching: enabled (1m expiration)\n")
		}
	}

	// Initialize cache for remote includes
	if setErr := eng.SetCacheEnabled(!noDrunCache); setErr != nil {
		_, _ = fmt.Fprintf(os.Stderr, "Warning: Failed to initialize remote include cache: %v\n", setErr)
	}

	// Ensure cleanup of temporary files
	defer eng.Cleanup()

	// Handle --list flag
	if listTasks {
		return ListAllTasks(eng, program)
	}

	// Determine target task and parse parameters
	var target string
	var params map[string]string

	if len(args) == 0 {
		// No arguments - try to find a default task or list tasks
		if defaultTask := FindDefaultTask(program); defaultTask != "" {
			target = defaultTask
		} else {
			return ListAllTasks(eng, program)
		}
		params = make(map[string]string)
	} else {
		// Resolve partial task name to full task name
		partialName := args[0]
		resolvedName, resolveErr := ResolvePartialTaskName(partialName, program)
		if resolveErr != nil {
			return fmt.Errorf("%w\n\nRun 'xdrun --list' to see all available tasks", resolveErr)
		}
		target = resolvedName

		// Show which task was resolved if it's a partial match
		if verbose && partialName != resolvedName {
			_, _ = fmt.Fprintf(os.Stdout, "🎯 Resolved '%s' → '%s'\n", partialName, resolvedName)
		}

		params = ParseTaskParameters(args[1:])
	}

	// Execute the task with parameters
	err = eng.ExecuteWithParamsAndFile(program, target, params, actualConfigFile)
	if err != nil {
		// An interrupted run exits with the signal status (130 for SIGINT, 143
		// for SIGTERM) so a caller such as a shell or CI step can tell Ctrl+C
		// apart from a task failure.
		if interruptErr, ok := stderrors.AsType[*engine.InterruptError](err); ok {
			fmt.Fprintf(os.Stderr, "Error: execution failed: %v\n", err)
			return &exitCodeError{code: interruptErr.ExitCode()}
		}
		// Check if it's a parameter validation error
		if paramErr, ok := stderrors.AsType[*errors.ParameterValidationError](err); ok {
			fmt.Fprintf(os.Stderr, "Error: %s\n", paramErr.Message)
			return &exitCodeError{code: 1}
		}
		fmt.Fprintf(os.Stderr, "Error: execution failed: %v\n", err)
		return &exitCodeError{code: 1}
	}

	return nil
}

// exitCodeError reports a failure that has already been written to stderr. It is
// returned instead of calling os.Exit here so that ExecuteTask's deferred
// eng.Cleanup() runs, and the command handler terminates with the exit code once
// that cleanup is done.
type exitCodeError struct {
	code int
}

func (e *exitCodeError) Error() string {
	return fmt.Sprintf("exit status %d", e.code)
}

// ListAllTasks lists all available tasks
func ListAllTasks(eng *engine.Engine, program *ast.Program) error {
	fmt.Println("Available tasks:")

	tasks := eng.ListTasks(program)
	if len(tasks) == 0 {
		fmt.Println("  (no tasks defined)")
		return nil
	}

	for _, task := range tasks {
		platformSuffix := ""
		if len(task.Platforms) > 0 {
			platformSuffix = " [" + platform.FormatList(task.Platforms) + "]"
		}
		fmt.Printf("  %-20s  %s\n", task.Name+platformSuffix, task.Description)
	}

	return nil
}

// FindDefaultTask finds a default task to run
func FindDefaultTask(program *ast.Program) string {
	// Look for common default task names. We restrict this to safe informational
	// tasks so orchestrations do not launch unless explicitly requested.
	defaultNames := []string{"default", "help"}

	for _, defaultName := range defaultNames {
		for _, task := range program.Tasks {
			if task.Name == defaultName {
				return task.Name
			}
		}
	}

	return ""
}

// ParseTaskParameters parses task parameters from command line arguments
// Supports format: param1=value1 param2=value2
func ParseTaskParameters(args []string) map[string]string {
	params := make(map[string]string)

	for _, arg := range args {
		if strings.Contains(arg, "=") {
			parts := strings.SplitN(arg, "=", 2)
			if len(parts) == 2 {
				params[parts[0]] = parts[1]
			}
		}
	}

	return params
}
