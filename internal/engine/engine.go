package engine

import (
	stderrors "errors"
	"fmt"
	"io"
	"maps"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/phillarmonic/drun/v2/internal/ast"
	"github.com/phillarmonic/drun/v2/internal/builtins"
	"github.com/phillarmonic/drun/v2/internal/cache"
	"github.com/phillarmonic/drun/v2/internal/detection"
	"github.com/phillarmonic/drun/v2/internal/domain/parameter"
	"github.com/phillarmonic/drun/v2/internal/domain/statement"
	"github.com/phillarmonic/drun/v2/internal/domain/task"
	"github.com/phillarmonic/drun/v2/internal/engine/executor"
	"github.com/phillarmonic/drun/v2/internal/engine/hooks"
	"github.com/phillarmonic/drun/v2/internal/engine/includes"
	"github.com/phillarmonic/drun/v2/internal/engine/interpolation"
	"github.com/phillarmonic/drun/v2/internal/engine/planner"
	"github.com/phillarmonic/drun/v2/internal/errors"
	"github.com/phillarmonic/drun/v2/internal/lexer"
	"github.com/phillarmonic/drun/v2/internal/parser"
	"github.com/phillarmonic/drun/v2/internal/platform"
	"github.com/phillarmonic/drun/v2/internal/provisioning"
	"github.com/phillarmonic/drun/v2/internal/remote"
	"github.com/phillarmonic/drun/v2/internal/types"
)

// SecretsManager defines the interface for managing secrets
type SecretsManager interface {
	Set(namespace, key, value string) error
	Get(namespace, key string) (string, error)
	Delete(namespace, key string) error
	Exists(namespace, key string) (bool, error)
	List(namespace string) ([]string, error)
	ListNamespaces() ([]string, error)
}

// Engine executes drun v2 programs directly
type Engine struct {
	output io.Writer
	input  io.Reader // interactive input for confirm/prompt (defaults to os.Stdin)

	// Secrets management
	secretsManager   SecretsManager
	httpsFetcher     *remote.HTTPSFetcher
	includesResolver *includes.Resolver
	paramArgRegex    *regexp.Regexp
	interpolator     *interpolation.Interpolator

	// Domain layer services
	taskRegistry   *task.Registry
	paramValidator *parameter.Validator
	depResolver    *task.DependencyResolver

	// Execution components
	planner  *planner.Planner
	executor *executor.Executor

	// Remote includes support
	cacheManager  *cache.Manager
	githubFetcher *remote.GitHubFetcher

	// Legacy regex patterns (still used by variable operations)
	quotedArgRegex          *regexp.Regexp
	drunhubFetcher          *remote.DrunhubFetcher
	provisionCommandRunner  func(command string, execCtx *ExecutionContext) error
	assumeYes               *bool // --yes/--no assumption for confirm/prompt; nil = no assumption
	newProvisioningResolver func(workingDir string) provisioningResolver
	newToolDetector         func() toolDetector
	ciLedger                *ciStepLedger
	taskModeOverride        string
	ciSummary               CISummaryFormat
	userProvisioningSources []string
	embeddedProvisionings   []provisioning.EmbeddedSource
	ignoreToolRequirements  bool
	allowToolVersionChanges bool
	folderTrusted           bool
	verbose                 bool
	dryRun                  bool
}

// lockedWriter serializes writes to a shared io.Writer. Parallel loop bodies
// and other concurrent components print through the same engine output, so
// without locking two goroutines can race on an underlying buffer.
type lockedWriter struct {
	w  io.Writer
	mu sync.Mutex
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

// ExecutionContext and ProjectContext moved to context.go

// NewEngine creates a new v2 execution engine with default options
// For backward compatibility - uses the new options-based constructor internally
func NewEngine(output io.Writer) *Engine {
	return NewEngineWithOptions(WithOutput(output))
}

// NewEngineWithOptions creates a new v2 execution engine with custom options
func NewEngineWithOptions(opts ...Option) *Engine {
	// Build options with defaults
	options := &EngineOptions{}
	for _, opt := range opts {
		opt(options)
	}
	options.applyDefaults()

	// Serialize writes to the shared output so parallel loop bodies and other
	// concurrent components cannot corrupt an underlying writer.
	out := options.Output
	if _, ok := out.(*lockedWriter); !ok {
		out = &lockedWriter{w: out}
	}

	// Create default fetchers and interpolator
	githubFetcher := remote.NewGitHubFetcher()
	httpsFetcher := remote.NewHTTPSFetcher()
	drunhubFetcher := remote.NewDrunhubFetcher(githubFetcher)
	interp := interpolation.NewInterpolator()
	embeddedProvisionings := append([]provisioning.EmbeddedSource(nil), options.EmbeddedProvisioningSources...)
	embeddedProvisionings = append(embeddedProvisionings, provisioning.DefaultEmbeddedSources()...)

	e := &Engine{
		output:           out,
		input:            options.Input,
		assumeYes:        options.AssumeYes,
		dryRun:           options.DryRun,
		verbose:          options.Verbose,
		taskModeOverride: options.TaskModeOverride,
		ciSummary:        normalizeCISummaryFormatOrDefault(options.CISummary),
		interpolator:     interp,
		githubFetcher:    githubFetcher,
		httpsFetcher:     httpsFetcher,
		drunhubFetcher:   drunhubFetcher,
		cacheManager:     options.CacheManager,

		// Domain services
		taskRegistry:   options.TaskRegistry,
		paramValidator: options.ParamValidator,
		depResolver:    options.DepResolver,

		// Secrets management
		secretsManager: options.SecretsManager,
		folderTrusted:  options.FolderTrusted,

		allowToolVersionChanges: options.AllowToolVersionChanges,
		ignoreToolRequirements:  options.IgnoreToolRequirements,
		userProvisioningSources: append([]string(nil), options.UserProvisioningSources...),
		embeddedProvisionings:   embeddedProvisionings,

		// Execution components
		planner: planner.NewPlanner(options.TaskRegistry, options.DepResolver),

		// Pre-compile regex patterns for performance (still used by variable operations)
		quotedArgRegex: regexp.MustCompile(`^([^(]+)\((.+)\)$`),
		paramArgRegex:  regexp.MustCompile(`^([^(]+)\(([^)]+)\)$`),
	}

	e.newToolDetector = func() toolDetector {
		return detection.NewDetector()
	}
	e.newProvisioningResolver = func(workingDir string) provisioningResolver {
		opts := []provisioning.Option{}
		if e.cacheManager != nil {
			opts = append(opts, provisioning.WithCacheManager(e.cacheManager))
		}
		if len(e.embeddedProvisionings) > 0 {
			opts = append(opts, provisioning.WithEmbeddedSources(e.embeddedProvisionings))
		}
		return provisioning.NewResolver(workingDir, opts...)
	}
	e.provisionCommandRunner = e.runProvisioningCommand

	// Set the engine as the domain statement executor
	e.executor = executor.NewExecutor(out, options.DryRun, e)

	// Initialize includes resolver
	e.includesResolver = includes.NewResolver(
		options.CacheManager,
		githubFetcher,
		httpsFetcher,
		drunhubFetcher,
		options.Verbose,
		out,
		ParseStringWithFilename,
	)

	// Set up interpolator callbacks for variable and builtin operations
	interp.SetResolveVariableOpsCallback(func(expr string, ctx any) string {
		if execCtx, ok := ctx.(*ExecutionContext); ok {
			if chain, err := e.parseVariableOperations(expr); err == nil && chain != nil {
				// A variable-operation chain stores its base as `$name` (or a bare
				// loop identifier), while the interpolator resolves Drun variables
				// only inside braces. Resolve the base as an interpolation expression
				// before applying the operation; otherwise operations run against the
				// literal text "$name".
				baseValue := interp.Interpolate("{"+chain.Variable+"}", execCtx)
				if result, err := e.applyVariableOperations(baseValue, chain, execCtx); err == nil {
					return result
				}
			}
		}
		return ""
	})

	interp.SetResolveBuiltinOpsCallback(func(funcName string, operations string, ctx any) (string, error) {
		if execCtx, ok := ctx.(*ExecutionContext); ok {
			// Create builtin context
			builtinCtx := &BuiltinContext{
				execCtx:        execCtx,
				secretsManager: e.secretsManager,
				dryRun:         e.dryRun,
			}
			if result, err := builtins.CallBuiltin(funcName, builtinCtx); err == nil {
				if chain, err := e.parseBuiltinOperations(operations); err == nil && chain != nil {
					return e.applyBuiltinOperations(result, chain, execCtx)
				}
			}
		}
		return "", stderrors.New("failed to resolve builtin operations")
	})

	interp.SetResolveBuiltinCallback(func(funcName string, args []string, ctx any) (string, error) {
		if execCtx, ok := ctx.(*ExecutionContext); ok {
			switch strings.ToLower(funcName) {
			case "orchestrate services", "orchestration services":
				if len(args) == 0 {
					return "", stderrors.New("orchestrate services requires an orchestration name")
				}
				return e.resolveOrchestrateServicesBuiltin(execCtx, args)
			}

			// Create builtin context
			builtinCtx := &BuiltinContext{
				execCtx:        execCtx,
				secretsManager: e.secretsManager,
				dryRun:         e.dryRun,
			}
			return builtins.CallBuiltin(funcName, builtinCtx, args...)
		}
		return "", stderrors.New("no execution context available")
	})

	return e
}

// SetDryRun enables or disables dry run mode
func (e *Engine) SetDryRun(dryRun bool) {
	e.dryRun = dryRun
}

// SetVerbose enables or disables verbose mode
func (e *Engine) SetVerbose(verbose bool) {
	e.verbose = verbose
}

// SetAllowUndefinedVars enables or disables strict variable checking
func (e *Engine) SetAllowUndefinedVars(allow bool) {
	e.interpolator.SetAllowUndefined(allow)
}

// SetCacheEnabled enables or disables remote include caching
func (e *Engine) SetCacheEnabled(enabled bool) error {
	var err error
	if enabled {
		e.cacheManager, err = cache.NewManager(1*time.Minute, false)
	} else {
		e.cacheManager, err = cache.NewManager(0, true) // disabled
	}
	e.includesResolver.SetCacheManager(e.cacheManager)
	return err
}

// Cleanup removes temporary files created during execution
func (e *Engine) Cleanup() {
	if e.includesResolver != nil {
		e.includesResolver.Cleanup()
	}
	if e.cacheManager != nil {
		_ = e.cacheManager.Close()
	}
}

// Execute runs a v2 program with no parameters
func (e *Engine) Execute(program *ast.Program, taskName string) error {
	return e.ExecuteWithParams(program, taskName, map[string]string{})
}

// ExecuteWithParams runs a v2 program with the given parameters
func (e *Engine) ExecuteWithParams(program *ast.Program, taskName string, params map[string]string) error {
	return e.ExecuteWithParamsAndFile(program, taskName, params, "")
}

// ExecuteWithParamsAndFile runs a v2 program with the given parameters and current file path
func (e *Engine) ExecuteWithParamsAndFile(program *ast.Program, taskName string, params map[string]string, currentFile string) error {
	if program == nil {
		return stderrors.New("program is nil")
	}

	// Start memory monitor to detect runaway execution
	monitor := NewMemoryMonitor(program)
	monitor.Start()
	defer monitor.Stop()

	// Register all tasks with domain registry
	e.taskRegistry.Clear() // Clear registry for fresh execution
	e.taskRegistry.SetCurrentPlatform(platform.Current())
	if err := e.registerTasks(program.Tasks, currentFile); err != nil {
		return fmt.Errorf("task registration failed: %w", err)
	}
	if err := task.ResolveInheritedToolRequirements(e.taskRegistry); err != nil {
		return fmt.Errorf("resolving task tool requirements: %w", err)
	}

	// Create project context for planning
	projectCtx, err := e.BuildProjectContext(program.Project, currentFile)
	if err != nil {
		return fmt.Errorf("creating project context: %w", err)
	}
	if registerErr := e.registerIncludedTasks(projectCtx, currentFile); registerErr != nil {
		return fmt.Errorf("included task registration failed: %w", registerErr)
	}

	// Check project-level tool requirements before planning/execution starts
	if checkErr := e.checkProjectToolRequirements(projectCtx); checkErr != nil {
		return checkErr // Execution fails immediately if project tools are missing
	}

	// Build planner context from project
	var plannerCtx *planner.ProjectContext
	if projectCtx != nil && projectCtx.HookManager != nil {
		plannerCtx = &planner.ProjectContext{
			Name:          projectCtx.Name,
			Version:       projectCtx.Version,
			SetupHooks:    projectCtx.HookManager.GetSetupHooks(),
			TeardownHooks: projectCtx.HookManager.GetTeardownHooks(),
			BeforeHooks:   projectCtx.HookManager.GetBeforeHooks(),
			AfterHooks:    projectCtx.HookManager.GetAfterHooks(),
		}
	}

	// Create comprehensive execution plan
	plan, err := e.planner.Plan(taskName, program, plannerCtx)
	if err != nil {
		return fmt.Errorf("execution planning failed: %w", err)
	}

	// Validate all secret references before execution starts
	// This ensures we fail fast if any secrets are missing, similar to Docker's COPY behavior
	// We validate after planning so we can check which secrets will be set during execution
	projectName := ""
	if projectCtx != nil {
		projectName = projectCtx.Name
	}
	if validateErr := e.validateSecrets(program, plan, projectName); validateErr != nil {
		return fmt.Errorf("secret validation failed: %w", validateErr)
	}

	if e.dryRun {
		_, _ = fmt.Fprintf(e.output, "[DRY RUN] Execution order: %v\n", plan.ExecutionOrder)
		if e.verbose {
			if planJSON, toErr := plan.ToJSON(); toErr == nil {
				_, _ = fmt.Fprintf(e.output, "[DRY RUN] Execution plan:\n%s\n", planJSON)
			}
		}
	}

	// Capture the process cwd once so that `use workdir` relative paths
	// always resolve from this baseline regardless of how many times it's called.
	originalCwd, err := os.Getwd()
	if err != nil {
		originalCwd = "" // fallback: will be re-resolved per call
	}

	// Own the interrupt path for the rest of the run. A Ctrl+C cancels the
	// running child through the context, and the first signal is remembered so
	// the run can exit with the signal status. Cleanup (finally, teardown)
	// detaches the context so it still runs.
	interrupts := newRunSignals()
	defer interrupts.Stop()

	// Create execution context with parameters
	ctx := &ExecutionContext{
		Parameters:         make(map[string]*types.Value, 8), // Pre-allocate for typical parameter count
		Variables:          make(map[string]string, 16),      // Pre-allocate for typical variable count
		TempDirs:           &tempDirTracker{},                // directories from `create temp dir`
		Project:            projectCtx,
		CurrentFile:        currentFile,
		Program:            program,
		OriginalWorkingDir: originalCwd,
		InterruptContext:   interrupts.Context(),
	}

	// Arm the per-step ci summary when the invoked task runs in ci mode.
	e.beginCIRun(resolvedTaskMode(plan.Tasks[plan.TargetTask].Mode, "", e.taskModeOverride))

	// Execute drun setup hooks from the execution plan
	if plan.Hooks != nil && len(plan.Hooks.SetupHooks) > 0 {
		if err := e.executor.ExecuteHooks("setup", plan.Hooks.SetupHooks, ctx, true); err != nil {
			return fmt.Errorf("setup hook failed: %w", err)
		}
	}

	// Remove directories made by `create temp dir` however the run ends. This
	// defer is registered before the teardown hook one, so it runs after it
	// (defers unwind last-in-first-out): a teardown hook may still read what a
	// task left in its temp directory.
	defer func() {
		_ = ctx.withoutInterrupt(func() error {
			e.removeTempDirs(ctx)
			return nil
		})
	}()

	// Execute drun teardown hooks on every outcome below, success or failure.
	// Teardown is cleanup, so a script that tears down a compose stack or a
	// temp directory in `on drun teardown` must still do so after a failed
	// step. It is registered once setup has succeeded (there is nothing to
	// tear down if setup failed) and runs after the task loop's own result is
	// decided, so the task's exit status and error are preserved: a teardown
	// failure is logged without replacing them.
	if plan.Hooks != nil && len(plan.Hooks.TeardownHooks) > 0 {
		defer func() {
			_ = ctx.withoutInterrupt(func() error {
				if hookErr := e.executor.ExecuteHooks("teardown", plan.Hooks.TeardownHooks, ctx, false); hookErr != nil {
					_, _ = fmt.Fprintf(e.output, "⚠️  teardown hook failed: %v\n", hookErr)
				}
				return nil
			})
		}()
	}

	// Execute all tasks in the planned execution order
	for _, currentTaskName := range plan.ExecutionOrder {
		// Get the task plan from the execution plan
		taskPlan, err := plan.GetTask(currentTaskName)
		if err != nil {
			return fmt.Errorf("task '%s' not found in plan: %w", currentTaskName, err)
		}

		// Set up parameters for this specific task using task plan
		if err := e.setupTaskParametersFromPlan(taskPlan, params, ctx); err != nil {
			return err
		}

		// Set current task name for globals access
		ctx.CurrentTask = currentTaskName
		ctx.CurrentTaskMode = resolvedTaskMode(taskPlan.Mode, plan.Tasks[plan.TargetTask].Mode, e.taskModeOverride)

		// Save workdir state so changes in this task don't leak to the next
		savedWorkingDir := ctx.WorkingDir

		// Execute before hooks only for the target task
		if currentTaskName == taskName && plan.Hooks != nil && len(plan.Hooks.BeforeHooks) > 0 {
			if err := e.executor.ExecuteHooks("before", plan.Hooks.BeforeHooks, ctx, true); err != nil {
				return fmt.Errorf("before hook failed: %w", err)
			}
		}

		// Execute task body directly using domain statements
		for _, stmt := range taskPlan.Body {
			if err := e.executeStatement(stmt, ctx); err != nil {
				ctx.WorkingDir = savedWorkingDir // restore on error too

				// A declined bare confirm gate stops the run gracefully:
				// print a notice and finish with success (exit 0), not as a
				// task failure.
				if stderrors.Is(err, errUserAborted) {
					e.finishCIRun(taskName, ciStatusPassed)
					_, _ = fmt.Fprintf(e.output, "⏹  Confirmation declined — stopping task '%s' (exit 0)\n", currentTaskName)
					return nil
				}
				e.finishCIRun(taskName, ciStatusFailed)

				taskErr := fmt.Errorf("task '%s' failed: %w", currentTaskName, err)
				// An interrupt is the run's result even when the script handles
				// the failure, so the command exits with the signal status.
				if sig := interrupts.Signal(); sig != nil {
					return &InterruptError{Signal: sig, Cause: taskErr}
				}
				return taskErr
			}

			// A catch-all clause can swallow the error a cancelled child raised.
			// The interrupt still ends the run once the statement (and its
			// finally block) has finished.
			if sig := interrupts.Signal(); sig != nil {
				e.finishCIRun(taskName, ciStatusFailed)
				return &InterruptError{Signal: sig}
			}
		}

		// Restore workdir after task completes
		ctx.WorkingDir = savedWorkingDir

		// Execute after hooks only for the target task (best-effort)
		if currentTaskName == taskName && plan.Hooks != nil && len(plan.Hooks.AfterHooks) > 0 {
			if err := e.executor.ExecuteHooks("after", plan.Hooks.AfterHooks, ctx, false); err != nil {
				// After hooks failures are logged but don't fail the execution
				_, _ = fmt.Fprintf(e.output, "⚠️  after hook failed: %v\n", err)
			}
		}
	}

	// Print the per-step ci summary once the full run is known.
	e.finishCIRun(taskName, ciStatusPassed)

	return nil
}

// registerTasks registers all tasks from the program into the domain registry
func (e *Engine) registerTasks(tasks []*ast.TaskStatement, currentFile string) error {
	for _, astTask := range tasks {
		domainTask, err := task.NewTask(astTask, "", currentFile)
		if err != nil {
			return fmt.Errorf("converting task %s: %w", astTask.Name, err)
		}
		if err := e.taskRegistry.Register(domainTask); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) registerIncludedTasks(projectCtx *ProjectContext, currentFile string) error {
	if projectCtx == nil || len(projectCtx.IncludedTasks) == 0 {
		return nil
	}

	names := make([]string, 0, len(projectCtx.IncludedTasks))
	for name := range projectCtx.IncludedTasks {
		names = append(names, name)
	}
	sort.Strings(names)

	for _, namespacedName := range names {
		namespace, _, ok := strings.Cut(namespacedName, ".")
		if !ok || namespace == "" {
			return fmt.Errorf("included task %q is missing namespace", namespacedName)
		}
		for _, astTask := range projectCtx.IncludedTasks[namespacedName] {
			domainTask, err := task.NewTask(astTask, namespace, currentFile)
			if err != nil {
				return fmt.Errorf("converting included task %s: %w", namespacedName, err)
			}
			if err := e.taskRegistry.RegisterNamespaced(domainTask); err != nil {
				return err
			}
		}
	}

	return nil
}

// setupTaskParametersFromPlan sets up parameters for a specific task using TaskPlan
func (e *Engine) setupTaskParametersFromPlan(taskPlan *planner.TaskPlan, params map[string]string, ctx *ExecutionContext) error {
	// First, add included/namespaced parameters from includes (e.g., docker.registry)
	if ctx.Project != nil && ctx.Project.IncludedParams != nil {
		for namespacedName, projectParam := range ctx.Project.IncludedParams {
			// Use the namespaced name as the key (e.g., "docker.registry")
			var rawValue string
			var hasValue bool

			// Included params won't be provided via CLI, so just use defaults
			if projectParam.HasDefault {
				rawValue = e.interpolateVariables(projectParam.DefaultValue, ctx)
				hasValue = true
			}

			if hasValue {
				// Determine parameter type
				paramType, err := types.ParseParameterType(projectParam.DataType)
				if err != nil {
					paramType = types.InferType(rawValue)
				}

				// Create typed value
				typedValue, err := types.NewValue(paramType, rawValue)
				if err != nil {
					return errors.NewParameterValidationError(fmt.Sprintf("included parameter '%s': invalid %s value '%s': %v",
						namespacedName, paramType, rawValue, err))
				}

				ctx.Parameters[namespacedName] = typedValue
			}
		}
	}

	// Then, add project-level parameters if they exist
	if ctx.Project != nil && ctx.Project.Parameters != nil {
		for paramName, projectParam := range ctx.Project.Parameters {
			var rawValue string
			var hasValue bool

			// Check if a value was provided via CLI
			if providedValue, exists := params[paramName]; exists {
				rawValue = providedValue
				hasValue = true
			} else if projectParam.HasDefault {
				rawValue = e.interpolateVariables(projectParam.DefaultValue, ctx)
				hasValue = true
			}

			if hasValue {
				paramType, err := types.ParseParameterType(projectParam.DataType)
				if err != nil {
					paramType = types.InferType(rawValue)
				}

				typedValue, err := types.NewValue(paramType, rawValue)
				if err != nil {
					return errors.NewParameterValidationError(fmt.Sprintf("project parameter '%s': invalid %s value '%s': %v",
						paramName, paramType, rawValue, err))
				}

				ctx.Parameters[paramName] = typedValue
			}
		}
	}

	// Finally, set up task-specific parameters with defaults and validation
	for _, param := range taskPlan.Parameters {
		var rawValue string
		var hasValue bool

		if providedValue, exists := params[param.Name]; exists {
			rawValue = providedValue
			hasValue = true
		} else if param.HasDefault {
			rawValue = e.interpolateVariables(param.DefaultValue, ctx)
			hasValue = true
		} else if param.Required {
			return errors.NewParameterValidationError(fmt.Sprintf("required parameter '%s' not provided", param.Name))
		}

		if hasValue {
			paramType, err := types.ParseParameterType(param.DataType)
			if err != nil {
				paramType = types.InferType(rawValue)
			}

			typedValue, err := types.NewValue(paramType, rawValue)
			if err != nil {
				return errors.NewParameterValidationError(fmt.Sprintf("parameter '%s': invalid %s value '%s': %v",
					param.Name, paramType, rawValue, err))
			}

			// Use domain validator
			domainParam := &parameter.Parameter{
				Name:         param.Name,
				Type:         param.Type,
				DefaultValue: param.DefaultValue,
				HasDefault:   param.HasDefault,
				Required:     param.Required,
				DataType:     param.DataType,
				Constraints:  param.Constraints,
				MinValue:     param.MinValue,
				MaxValue:     param.MaxValue,
				Pattern:      param.Pattern,
				PatternMacro: param.PatternMacro,
				EmailFormat:  param.EmailFormat,
				Variadic:     param.Variadic,
			}

			if err := e.paramValidator.Validate(domainParam, typedValue); err != nil {
				return errors.NewParameterValidationError(fmt.Sprintf("parameter '%s': %v", param.Name, err))
			}

			ctx.Parameters[param.Name] = typedValue
		}
	}

	return nil
}

// setupTaskParameters sets up parameters for a specific task (deprecated - use setupTaskParametersFromPlan)
func (e *Engine) setupTaskParameters(task *ast.TaskStatement, params map[string]string, ctx *ExecutionContext) error {
	// First, add included/namespaced parameters from includes (e.g., docker.registry)
	if ctx.Project != nil && ctx.Project.IncludedParams != nil {
		for namespacedName, projectParam := range ctx.Project.IncludedParams {
			// Use the namespaced name as the key (e.g., "docker.registry")
			// Check if user provided a value via CLI (they won't, but check anyway)
			var rawValue string
			var hasValue bool

			// Included params won't be provided via CLI, so just use defaults
			if projectParam.HasDefault {
				rawValue = e.interpolateVariables(projectParam.DefaultValue, ctx)
				hasValue = true
			}

			if hasValue {
				// Determine parameter type
				paramType, err := types.ParseParameterType(projectParam.DataType)
				if err != nil {
					paramType = types.InferType(rawValue)
				}

				// Create typed value
				typedValue, err := types.NewValue(paramType, rawValue)
				if err != nil {
					return errors.NewParameterValidationError(fmt.Sprintf("included parameter '%s': invalid %s value '%s': %v",
						namespacedName, paramType, rawValue, err))
				}

				// Store with namespaced key so it can be accessed as $params.docker.registry
				ctx.Parameters[namespacedName] = typedValue
			}
		}
	}

	// Then, add project-level parameters if they exist
	if ctx.Project != nil && ctx.Project.Parameters != nil {
		for paramName, projectParam := range ctx.Project.Parameters {
			// Check if user provided a value via CLI
			var rawValue string
			var hasValue bool

			if providedValue, exists := params[paramName]; exists {
				rawValue = providedValue
				hasValue = true
			} else if projectParam.HasDefault {
				rawValue = e.interpolateVariables(projectParam.DefaultValue, ctx)
				hasValue = true
			}

			if hasValue {
				// Determine parameter type
				paramType, err := types.ParseParameterType(projectParam.DataType)
				if err != nil {
					paramType = types.InferType(rawValue)
				}

				// Create typed value
				typedValue, err := types.NewValue(paramType, rawValue)
				if err != nil {
					return errors.NewParameterValidationError(fmt.Sprintf("project parameter '%s': invalid %s value '%s': %v",
						paramName, paramType, rawValue, err))
				}

				// Convert AST project parameter to domain parameter and validate using domain validator
				domainParam := &parameter.Parameter{
					Name:         paramName,
					Type:         "given", // project parameters are "given" type
					DefaultValue: projectParam.DefaultValue,
					HasDefault:   projectParam.HasDefault,
					Required:     false, // project parameters always have defaults
					DataType:     projectParam.DataType,
					Constraints:  projectParam.Constraints,
					MinValue:     projectParam.MinValue,
					MaxValue:     projectParam.MaxValue,
					Pattern:      projectParam.Pattern,
					PatternMacro: projectParam.PatternMacro,
					EmailFormat:  projectParam.EmailFormat,
				}

				// Use domain validator
				if err := e.paramValidator.Validate(domainParam, typedValue); err != nil {
					return errors.NewParameterValidationError(fmt.Sprintf("project parameter '%s': %v", paramName, err))
				}

				ctx.Parameters[paramName] = typedValue
			}
		}
	}

	// Set up task-specific parameters with defaults and validation
	for _, param := range task.Parameters {
		var rawValue string
		var hasValue bool

		if providedValue, exists := params[param.Name]; exists {
			rawValue = providedValue
			hasValue = true
		} else if param.HasDefault {
			// For parameters with default values (both required and optional), use the default
			// Interpolate the default value if it contains braces (for builtin function calls)
			rawValue = e.interpolateVariables(param.DefaultValue, ctx)
			hasValue = true
		} else if param.Required {
			return errors.NewParameterValidationError(fmt.Sprintf("required parameter '%s' not provided", param.Name))
		}

		// Create typed value if we have a value
		if hasValue {
			// Determine parameter type
			paramType, err := types.ParseParameterType(param.DataType)
			if err != nil {
				// Fall back to type inference if parsing fails
				paramType = types.InferType(rawValue)
			}

			// Create typed value
			typedValue, err := types.NewValue(paramType, rawValue)
			if err != nil {
				return errors.NewParameterValidationError(fmt.Sprintf("parameter '%s': invalid %s value '%s': %v",
					param.Name, paramType, rawValue, err))
			}

			// Convert AST parameter to domain parameter and validate using domain validator
			domainParam := &parameter.Parameter{
				Name:         param.Name,
				Type:         param.Type,
				DefaultValue: param.DefaultValue,
				HasDefault:   param.HasDefault,
				Required:     param.Required,
				DataType:     param.DataType,
				Constraints:  param.Constraints,
				MinValue:     param.MinValue,
				MaxValue:     param.MaxValue,
				Pattern:      param.Pattern,
				PatternMacro: param.PatternMacro,
				EmailFormat:  param.EmailFormat,
				Variadic:     param.Variadic,
			}

			// Use domain validator
			if err := e.paramValidator.Validate(domainParam, typedValue); err != nil {
				return errors.NewParameterValidationError(fmt.Sprintf("parameter '%s': %v", param.Name, err))
			}

			ctx.Parameters[param.Name] = typedValue
		}
	}

	return nil
}

// BuildProjectContext creates a ProjectContext from a project statement
func (e *Engine) BuildProjectContext(project *ast.ProjectStatement, currentFile string) (*ProjectContext, error) {
	if project == nil {
		//nolint:nilnil // nil project block is a supported input; nil context signals "no project declared" to callers that guard with != nil
		return nil, nil
	}

	ctx := &ProjectContext{
		Name:              project.Name,
		Version:           project.Version,
		Settings:          make(map[string]string, 8),                          // Pre-allocate for typical settings count
		Parameters:        make(map[string]*ast.ProjectParameterStatement, 8),  // Pre-allocate for project parameters
		Snippets:          make(map[string]*ast.SnippetStatement, 8),           // Pre-allocate for snippets
		HookManager:       hooks.NewManager(),                                  // Initialize hooks manager
		ShellConfigs:      make(map[string]*ast.PlatformShellConfig, 4),        // Pre-allocate for typical platform count
		IncludedSnippets:  make(map[string]*ast.SnippetStatement, 16),          // Pre-allocate for included snippets
		IncludedTemplates: make(map[string]*ast.TaskTemplateStatement, 16),     // Pre-allocate for included templates
		IncludedTasks:     make(map[string][]*ast.TaskStatement, 16),           // Pre-allocate for included tasks
		IncludedSettings:  make(map[string]string, 16),                         // Pre-allocate for included settings
		IncludedParams:    make(map[string]*ast.ProjectParameterStatement, 16), // Pre-allocate for included parameters
		IncludedFiles:     make(map[string]bool, 4),                            // Pre-allocate for included files
	}

	// Process project settings
	for _, setting := range project.Settings {
		switch s := setting.(type) {
		case *ast.SetStatement:
			// Convert expression to string representation
			if s.Value != nil {
				ctx.Settings[s.Key] = s.Value.String()
			}
		case *ast.ProjectParameterStatement:
			// Store project-level parameter
			ctx.Parameters[s.Name] = s
		case *ast.SnippetStatement:
			// Store snippet for later use
			ctx.Snippets[s.Name] = s
		case *ast.LifecycleHook:
			// Convert AST statements to domain statements
			domainBody, err := statement.FromASTList(s.Body)
			if err != nil {
				return nil, fmt.Errorf("converting %s hook body: %w", s.Type, err)
			}

			switch s.Type {
			case "before":
				ctx.HookManager.RegisterBeforeHooks(domainBody)
			case "after":
				ctx.HookManager.RegisterAfterHooks(domainBody)
			case "setup":
				ctx.HookManager.RegisterSetupHooks(domainBody)
			case "teardown":
				ctx.HookManager.RegisterTeardownHooks(domainBody)
			}
		case *ast.ShellConfigStatement:
			// Store shell configurations for each platform
			for platformName, config := range s.Platforms {
				normalized := platformName
				if canonical, err := platform.Normalize(platformName); err == nil {
					normalized = canonical
				}
				ctx.ShellConfigs[normalized] = config
			}
		case *ast.IncludeStatement:
			// Process include statement
			e.includesResolver.ProcessInclude(ctx, s, currentFile)
		case *ast.RequiresToolsStatement:
			// Store project-level tool requirements for startup validation
			for _, astTool := range s.Tools {
				var constraints []statement.VersionConstraint
				for _, c := range astTool.Constraints {
					constraints = append(constraints, statement.VersionConstraint{
						Operator: c.Operator,
						Version:  c.Version,
					})
				}
				ctx.RequiredTools = append(ctx.RequiredTools, statement.ToolRequirement{
					Name:          astTool.Name,
					Constraints:   constraints,
					AutoProvision: astTool.AutoProvision,
				})
			}
			for _, source := range s.TaskSources {
				ctx.RequiredToolTaskRefs = append(ctx.RequiredToolTaskRefs, source.Tasks...)
			}
		case *ast.ProvisioningSourcesStatement:
			ctx.ProvisioningSources = append(ctx.ProvisioningSources, s.Sources...)
		case *ast.GitPolicyStatement:
			// Convert to domain statement immediately since it's small and pure data
			domainStmt, err := statement.FromAST(s)
			if err == nil {
				if policy, ok := domainStmt.(*statement.GitPolicy); ok {
					ctx.GitPolicy = policy
				}
			}
		case *ast.SCMRegistryStatement:
			ctx.SCMRegistry = s
		}
	}

	return ctx, nil
}

// executeTask executes a single task with the given context (AST version for templates)
func (e *Engine) executeTask(task *ast.TaskStatement, ctx *ExecutionContext) error {
	if err := enforceDeclarationPlatform("task", task.Name, task.Annotations); err != nil {
		return err
	}

	prevTaskMode := ctx.CurrentTaskMode
	ctx.CurrentTaskMode = resolvedTaskMode(task.Mode, prevTaskMode, e.taskModeOverride)
	defer func() {
		ctx.CurrentTaskMode = prevTaskMode
	}()

	if e.dryRun {
		_, _ = fmt.Fprintf(e.output, "[DRY RUN] Would execute task: %s\n", task.Name)
		if task.Description != "" {
			_, _ = fmt.Fprintf(e.output, "[DRY RUN] Description: %s\n", task.Description)
		}
		// Convert AST statements to domain and execute
		for _, astStmt := range task.Body {
			domainStmt, err := statement.FromAST(astStmt)
			if err != nil {
				return fmt.Errorf("converting statement: %w", err)
			}
			if err := e.executeStatement(domainStmt, ctx); err != nil {
				return err
			}
		}
		return nil
	}

	// Execute each statement in the task body (convert AST to domain)
	for _, astStmt := range task.Body {
		domainStmt, err := statement.FromAST(astStmt)
		if err != nil {
			return fmt.Errorf("converting statement: %w", err)
		}
		if err := e.executeStatement(domainStmt, ctx); err != nil {
			return err
		}
	}

	return nil
}

// ExecuteStatement executes a single AST statement (implements executor.StatementExecutor)
// Converts AST to domain before execution
func (e *Engine) ExecuteStatement(stmt ast.Statement, ctx any) error {
	execCtx, ok := ctx.(*ExecutionContext)
	if !ok {
		return stderrors.New("invalid execution context type")
	}
	// Convert AST to domain
	domainStmt, err := statement.FromAST(stmt)
	if err != nil {
		return fmt.Errorf("converting statement: %w", err)
	}
	return e.executeStatement(domainStmt, execCtx)
}

// ExecuteDomainStatement executes a single domain statement (implements executor.DomainStatementExecutor)
func (e *Engine) ExecuteDomainStatement(stmt statement.Statement, ctx any) error {
	execCtx, ok := ctx.(*ExecutionContext)
	if !ok {
		return stderrors.New("invalid execution context type")
	}
	return e.executeStatement(stmt, execCtx)
}

// executeStatement executes a single AST statement (action, parameter, conditional, etc.)
// Note: executeASTStatement removed - all execution now uses domain statements
// TaskFromTemplate converted to domain at parse time like other statements

// executeStatement executes domain statements directly
func (e *Engine) executeStatement(stmt statement.Statement, ctx *ExecutionContext) error {
	switch s := stmt.(type) {
	case *statement.Action:
		return e.executeAction(s, ctx)
	case *statement.Shell:
		return e.executeShell(s, ctx)
	case *statement.Variable:
		return e.executeVariable(s, ctx)
	case *statement.Conditional:
		return e.executeConditional(s, ctx)
	case *statement.Loop:
		return e.executeLoop(s, ctx)
	case *statement.Try:
		return e.executeTry(s, ctx)
	case *statement.Throw:
		return e.executeThrow(s, ctx)
	case *statement.Break:
		return e.executeBreak(s, ctx)
	case *statement.Continue:
		return e.executeContinue(s, ctx)
	case *statement.Docker:
		return e.executeDocker(s, ctx)
	case *statement.Git:
		return e.executeGit(s, ctx)
	case *statement.GitQuery:
		return e.executeGitQuery(s, ctx)
	case *statement.GitEnsureVersion:
		return e.executeGitEnsureVersion(s, ctx)
	case *statement.HTTP:
		return e.executeHTTP(s, ctx)
	case *statement.Download:
		return e.executeDownload(s, ctx)
	case *statement.Network:
		return e.executeNetwork(s, ctx)
	case *statement.Wait:
		return e.executeWait(s, ctx)
	case *statement.Open:
		return e.executeOpen(s, ctx)
	case *statement.Confirm:
		return e.executeConfirm(s, ctx)
	case *statement.Prompt:
		return e.executePrompt(s, ctx)
	case *statement.File:
		return e.executeFile(s, ctx)
	case *statement.FileValue:
		return e.executeFileValue(s, ctx)
	case *statement.Changelog:
		return e.executeChangelog(s, ctx)
	case *statement.Detection:
		return e.executeDetection(s, ctx)
	case *statement.TaskCall:
		return e.executeTaskCall(s, ctx)
	case *statement.TaskFromTemplate:
		return e.executeTaskFromTemplate(s, ctx)
	case *statement.UseSnippet:
		return e.executeUseSnippet(s, ctx)
	case *statement.Secret:
		return e.executeSecret(s, ctx)
	case *statement.Orchestration:
		return e.executeOrchestration(s, ctx)
	case *statement.ChangeWorkdir:
		return e.executeChangeWorkdir(s, ctx)
	case *statement.RequiresTools:
		return e.executeRequiresTools(s, ctx)
	case *statement.GitValidate:
		return e.executeGitValidate(s, ctx)
	case *statement.GitPolicy:
		// Processed during project setup, ignored during execution
		return nil
	default:
		return fmt.Errorf("unknown domain statement type: %T", stmt)
	}
}

// executeAction executes a single action statement
func (e *Engine) executeAction(action *statement.Action, ctx *ExecutionContext) error {
	// Interpolate variables in the message
	interpolatedMessage, err := e.interpolateVariablesWithError(action.Message, ctx)
	if err != nil {
		return fmt.Errorf("in %s statement: %w", action.ActionType, err)
	}

	if e.dryRun {
		_, _ = fmt.Fprintf(e.output, "[DRY RUN] %s: %s\n", action.ActionType, interpolatedMessage)
		return nil
	}

	// Map actions to output with appropriate formatting and emojis
	switch action.ActionType {
	case "info":
		_, _ = fmt.Fprintf(e.output, "ℹ️  %s\n", interpolatedMessage)
	case "step":
		// Record the step for the ci-mode summary before printing its banner.
		e.recordCIStep(interpolatedMessage, ctx)

		// Optional line breaks - only add if explicitly requested
		if action.LineBreakBefore {
			_, _ = fmt.Fprintln(e.output)
		}

		// Render each line within a box sized to the longest visible line.
		lines := strings.Split(interpolatedMessage, "\n")
		maxWidth := 0
		for _, line := range lines {
			if width := utf8.RuneCountInString(line); width > maxWidth {
				maxWidth = width
			}
		}

		horizontal := strings.Repeat("─", maxWidth+2)
		_, _ = fmt.Fprintf(e.output, "┌%s┐\n", horizontal)
		for _, line := range lines {
			padding := maxWidth - utf8.RuneCountInString(line)
			_, _ = fmt.Fprintf(e.output, "│ %s%s │\n", line, strings.Repeat(" ", padding))
		}
		_, _ = fmt.Fprintf(e.output, "└%s┘\n", horizontal)

		// Optional line break after
		if action.LineBreakAfter {
			_, _ = fmt.Fprintln(e.output)
		}
	case "warn", "warning":
		_, _ = fmt.Fprintf(e.output, "⚠️  %s\n", interpolatedMessage)
	case "error":
		_, _ = fmt.Fprintf(e.output, "❌  %s\n", interpolatedMessage)
	case "success":
		_, _ = fmt.Fprintf(e.output, "✅  %s\n", interpolatedMessage)
	case "fail":
		_, _ = fmt.Fprintf(e.output, "💥  %s\n", interpolatedMessage)
		// Return the message as-is: the engine already wraps statement errors
		// with "task '<name>' failed: ..." on the way out.
		return fmt.Errorf("%s", interpolatedMessage)
	case "echo":
		// Process \n escape sequences for newlines
		processedMessage := strings.ReplaceAll(interpolatedMessage, "\\n", "\n")
		_, _ = fmt.Fprintf(e.output, "%s\n", processedMessage)
	default:
		return fmt.Errorf("unknown action: %s", action.ActionType)
	}

	return nil
}

// executeTaskCall executes a task call statement
func (e *Engine) executeTaskCall(callStmt *statement.TaskCall, ctx *ExecutionContext) error {
	// Resolve with-values here so a caller can forward its own parameters
	// (with app-version="{$app-version}"). The callee does not inherit
	// those parameters; leaving the placeholder raw makes the lookup return itself.
	resolvedParams, err := e.resolveCallParameters(callStmt.Parameters, ctx)
	if err != nil {
		return fmt.Errorf("call task '%s': %w", callStmt.TaskName, err)
	}

	if e.dryRun {
		_, _ = fmt.Fprintf(e.output, "[DRY RUN] Would call task: %s\n", callStmt.TaskName)
		if len(resolvedParams) > 0 {
			_, _ = fmt.Fprintf(e.output, "[DRY RUN] With parameters: %v\n", resolvedParams)
		}
		return nil
	}

	targetTask, taskNamespace, err := e.resolveTaskReference(ctx, callStmt.TaskName)
	if err != nil {
		return err
	}

	// Create a new execution context for the called task
	callCtx := &ExecutionContext{
		Parameters:       make(map[string]*types.Value, 8),
		Variables:        make(map[string]string, 16),
		TempDirs:         ctx.TempDirs, // temp dirs made by the callee belong to the run
		Project:          ctx.Project,
		CurrentFile:      ctx.CurrentFile,
		CurrentTask:      callStmt.TaskName,
		CurrentTaskMode:  resolvedTaskMode(targetTask.Mode, ctx.CurrentTaskMode, e.taskModeOverride),
		CurrentNamespace: taskNamespace, // Set namespace for transitive resolution
		Program:          ctx.Program,
	}

	// Copy current variables to the new context
	maps.Copy(callCtx.Variables, ctx.Variables)

	// Set up parameters for the called task
	if err := e.setupTaskParameters(targetTask, resolvedParams, callCtx); err != nil {
		return fmt.Errorf("failed to setup parameters for task '%s': %w", callStmt.TaskName, err)
	}

	// Execute the called task
	if err := e.executeTask(targetTask, callCtx); err != nil {
		return fmt.Errorf("task '%s' failed: %w", callStmt.TaskName, err)
	}

	// Copy back any new variables that might have been set in the called task
	maps.Copy(ctx.Variables, callCtx.Variables)

	return nil
}

// resolveCallParameters interpolates call-task arguments in the caller's context.
func (e *Engine) resolveCallParameters(params map[string]string, ctx *ExecutionContext) (map[string]string, error) {
	if len(params) == 0 {
		return params, nil
	}

	names := make([]string, 0, len(params))
	for name := range params {
		names = append(names, name)
	}
	sort.Strings(names)

	resolved := make(map[string]string, len(params))
	for _, name := range names {
		value, err := e.interpolateVariablesWithError(params[name], ctx)
		if err != nil {
			return nil, fmt.Errorf("parameter '%s': %w", name, err)
		}
		resolved[name] = value
	}
	return resolved, nil
}

// executeUseSnippet executes a snippet by running its body statements
func (e *Engine) executeUseSnippet(useStmt *statement.UseSnippet, ctx *ExecutionContext) error {
	if e.dryRun {
		_, _ = fmt.Fprintf(e.output, "[DRY RUN] Would execute snippet: %s\n", useStmt.SnippetName)
		return nil
	}

	// Find the snippet in the project context
	if ctx.Project == nil {
		return fmt.Errorf("snippet '%s' not found: no project context", useStmt.SnippetName)
	}

	var snippet *ast.SnippetStatement
	var exists bool

	var snippetNamespace string // Track if snippet is from an included project

	// Check if it's a namespaced reference (contains dot)
	if strings.Contains(useStmt.SnippetName, ".") {
		// Look in included snippets
		snippet, exists = ctx.Project.IncludedSnippets[useStmt.SnippetName]
		// Extract namespace (everything before the last dot)
		if exists {
			parts := strings.Split(useStmt.SnippetName, ".")
			if len(parts) > 1 {
				snippetNamespace = parts[0]
			}
		}
	} else {
		// Try current namespace first (for transitive resolution)
		if ctx.CurrentNamespace != "" {
			namespacedName := ctx.CurrentNamespace + "." + useStmt.SnippetName
			snippet, exists = ctx.Project.IncludedSnippets[namespacedName]
			if exists {
				snippetNamespace = ctx.CurrentNamespace
			}
		}

		// If not found in namespace, look in local snippets
		if !exists {
			snippet, exists = ctx.Project.Snippets[useStmt.SnippetName]
		}
	}

	if !exists {
		return fmt.Errorf("snippet '%s' not found", useStmt.SnippetName)
	}

	if err := enforceDeclarationPlatform("snippet", snippet.Name, snippet.Annotations); err != nil {
		return err
	}

	// Save the current namespace and set new one if snippet is from included project
	oldNamespace := ctx.CurrentNamespace
	if snippetNamespace != "" {
		ctx.CurrentNamespace = snippetNamespace
	}
	defer func() {
		ctx.CurrentNamespace = oldNamespace
	}()

	// Execute all statements in the snippet body (convert AST to domain)
	for _, astStmt := range snippet.Body {
		domainStmt, err := statement.FromAST(astStmt)
		if err != nil {
			return fmt.Errorf("converting snippet statement: %w", err)
		}
		if err := e.executeStatement(domainStmt, ctx); err != nil {
			return fmt.Errorf("error executing snippet '%s': %w", useStmt.SnippetName, err)
		}
	}

	return nil
}

// executeTaskFromTemplate instantiates and executes a task from a template
func (e *Engine) executeTaskFromTemplate(tfts *statement.TaskFromTemplate, ctx *ExecutionContext) error {
	if e.dryRun {
		_, _ = fmt.Fprintf(e.output, "[DRY RUN] Would instantiate task '%s' from template '%s'\n", tfts.Name, tfts.TemplateName)
		return nil
	}

	// Find the template in the program
	if ctx.Program == nil || ctx.Program.Templates == nil {
		return fmt.Errorf("template '%s' not found: no templates defined", tfts.TemplateName)
	}

	var template *ast.TaskTemplateStatement
	for _, tmpl := range ctx.Program.Templates {
		if tmpl.Name == tfts.TemplateName {
			template = tmpl
			break
		}
	}

	if template == nil {
		return fmt.Errorf("template '%s' not found", tfts.TemplateName)
	}

	if err := enforceDeclarationPlatform("template task", template.Name, template.Annotations); err != nil {
		return err
	}

	// Create a new execution context for the instantiated task
	taskCtx := &ExecutionContext{
		Parameters:  make(map[string]*types.Value, 8),
		Variables:   make(map[string]string, 16),
		TempDirs:    ctx.TempDirs, // temp dirs made by the callee belong to the run
		Project:     ctx.Project,
		CurrentFile: ctx.CurrentFile,
		CurrentTask: tfts.Name,
		Program:     ctx.Program,
	}

	// Copy current variables to the new context
	maps.Copy(taskCtx.Variables, ctx.Variables)

	// Set up parameters from the template with overrides from the instantiation
	for _, param := range template.Parameters {
		var rawValue string
		var hasValue bool

		// Check if there's an override value
		if overrideValue, exists := tfts.Overrides[param.Name]; exists {
			rawValue = overrideValue
			hasValue = true
		} else if param.HasDefault {
			// Use the template's default value
			rawValue = e.interpolateVariables(param.DefaultValue, taskCtx)
			hasValue = true
		} else if param.Required {
			return fmt.Errorf("required parameter '%s' not provided for template '%s'", param.Name, tfts.TemplateName)
		}

		// Create typed value if we have a value
		if hasValue {
			paramType, err := types.ParseParameterType(param.DataType)
			if err != nil {
				paramType = types.InferType(rawValue)
			}

			typedValue, err := types.NewValue(paramType, rawValue)
			if err != nil {
				return fmt.Errorf("parameter '%s': invalid %s value '%s': %w",
					param.Name, paramType, rawValue, err)
			}

			// Convert AST parameter to domain parameter and validate using domain validator
			domainParam := &parameter.Parameter{
				Name:         param.Name,
				Type:         param.Type,
				DefaultValue: param.DefaultValue,
				HasDefault:   param.HasDefault,
				Required:     param.Required,
				DataType:     param.DataType,
				Constraints:  param.Constraints,
				MinValue:     param.MinValue,
				MaxValue:     param.MaxValue,
				Pattern:      param.Pattern,
				PatternMacro: param.PatternMacro,
				EmailFormat:  param.EmailFormat,
				Variadic:     param.Variadic,
			}

			// Use domain validator
			if err := e.paramValidator.Validate(domainParam, typedValue); err != nil {
				return fmt.Errorf("parameter '%s': %w", param.Name, err)
			}

			taskCtx.Parameters[param.Name] = typedValue
		}
	}

	// Execute the template body (convert AST to domain)
	for _, astStmt := range template.Body {
		domainStmt, err := statement.FromAST(astStmt)
		if err != nil {
			return fmt.Errorf("converting template statement: %w", err)
		}
		if err := e.executeStatement(domainStmt, taskCtx); err != nil {
			return fmt.Errorf("error executing template task '%s': %w", tfts.Name, err)
		}
	}

	// Copy back any new variables that might have been set
	maps.Copy(ctx.Variables, taskCtx.Variables)

	return nil
}

func (e BreakError) Error() string {
	if e.Condition != "" {
		return "break when " + e.Condition
	}
	return "break"
}

func (e ContinueError) Error() string {
	if e.Condition != "" {
		return "continue if " + e.Condition
	}
	return "continue"
}

// ListTasks returns a list of available tasks in the program
func (e *Engine) ListTasks(program *ast.Program) []TaskInfo {
	// Register tasks with domain registry for listing
	e.taskRegistry.Clear()
	_ = e.registerTasks(program.Tasks, "")

	// Get tasks from domain registry
	domainTasks := e.taskRegistry.List()

	tasks := make([]TaskInfo, 0, len(domainTasks))
	for _, domainTask := range domainTasks {
		info := TaskInfo{
			Name:        domainTask.Name,
			Description: domainTask.Description,
			Platforms:   append([]string(nil), domainTask.Platforms...),
		}
		if info.Description == "" {
			info.Description = "No description"
		}
		tasks = append(tasks, info)
	}
	return tasks
}

// TaskInfo represents information about a task
type TaskInfo struct {
	Name        string
	Description string
	Platforms   []string
}

// ExecuteString is a convenience function that parses and executes v2 source code
func ExecuteString(input string, taskName string, output io.Writer) error {
	lexer := lexer.NewLexer(input)
	parser := parser.NewParser(lexer)
	program := parser.ParseProgram()

	if len(parser.Errors()) > 0 {
		return fmt.Errorf("parse errors: %s", strings.Join(parser.Errors(), "; "))
	}

	engine := NewEngine(output)
	return engine.Execute(program, taskName)
}

// ParseString is a convenience function that parses v2 source code
func ParseString(input string) (*ast.Program, error) {
	return ParseStringWithFilename(input, "<input>")
}

// ParseStringWithFilename parses v2 source code with filename for better error reporting
func ParseStringWithFilename(input, filename string) (*ast.Program, error) {
	lexer := lexer.NewLexer(input)
	parser := parser.NewParserWithSource(lexer, filename, input)
	program := parser.ParseProgram()

	// Check for enhanced errors first
	if parser.ErrorList() != nil && parser.ErrorList().HasErrors() {
		return nil, parser.ErrorList()
	}

	// Fallback to legacy errors
	if len(parser.Errors()) > 0 {
		return nil, fmt.Errorf("parse errors: %s", strings.Join(parser.Errors(), "; "))
	}

	return program, nil
}

// interpolateVariables replaces {variable} placeholders with actual values
func (e *Engine) interpolateVariables(message string, ctx *ExecutionContext) string {
	return e.interpolator.Interpolate(message, ctx)
}

// interpolateVariablesWithError replaces {variable} placeholders with actual values and returns any undefined variable errors
func (e *Engine) interpolateVariablesWithError(message string, ctx *ExecutionContext) (string, error) {
	return e.interpolator.InterpolateWithError(message, ctx)
}

// progressWriter wraps io.Writer to track progress
type progressWriter struct {
	onProgress func(int64)
	total      int64
	written    int64
}

func (pw *progressWriter) Write(p []byte) (int, error) {
	n := len(p)
	pw.written += int64(n)
	if pw.onProgress != nil {
		pw.onProgress(pw.written)
	}
	return n, nil
}

// formatBytes formats bytes into human-readable string
func formatBytes(bytes int64) string {
	const unit = 1024
	if bytes < unit {
		return fmt.Sprintf("%d B", bytes)
	}
	div, exp := int64(unit), 0
	for n := bytes / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(bytes)/float64(div), "KMGTPE"[exp])
}

// formatDuration formats duration into human-readable string
func formatDuration(d time.Duration) string {
	if d < time.Second {
		return "0s"
	}
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	if d < time.Hour {
		return fmt.Sprintf("%dm%ds", int(d.Minutes()), int(d.Seconds())%60)
	}
	return fmt.Sprintf("%dh%dm", int(d.Hours()), int(d.Minutes())%60)
}
