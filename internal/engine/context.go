package engine

import (
	"context"
	"sync"

	"github.com/phillarmonic/drun/v2/internal/ast"
	"github.com/phillarmonic/drun/v2/internal/domain/statement"
	"github.com/phillarmonic/drun/v2/internal/engine/hooks"
	"github.com/phillarmonic/drun/v2/internal/engine/interpolation"
	"github.com/phillarmonic/drun/v2/internal/types"
)

// ExecutionContext holds parameter values and other runtime context
type ExecutionContext struct {
	CurrentCaughtError error
	InterruptContext   context.Context         // cancelled when the run is interrupted; nil outside a run and during cleanup
	Parameters         map[string]*types.Value // parameter name -> typed value
	Variables          map[string]string       // captured variables from shell commands
	Lists              map[string][]string     // captured variables stored one element per line
	TempDirs           *tempDirTracker         // directories from `create temp dir`, removed when the run ends
	Project            *ProjectContext         // project-level settings and hooks
	Program            *ast.Program            // the AST program being executed
	CurrentFile        string                  // path to the current drun file being executed
	CurrentTask        string                  // name of the currently executing task
	CurrentTaskMode    string                  // execution mode of the current task (e.g. "ci" or "normal")
	CurrentNamespace   string                  // namespace of currently executing task/template (for transitive resolution)
	WorkingDir         string                  // override working directory for shell commands (empty = use process cwd)
	OriginalWorkingDir string                  // the cwd captured at task start; relative paths are resolved from here
}

// tempDirTracker records the directories created by `create temp dir`. The
// tracker is shared by every context derived from a run, so a directory made
// inside a loop body or a called task is still removed when the run ends.
type tempDirTracker struct {
	paths []string
	mu    sync.Mutex
}

func (t *tempDirTracker) add(path string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.paths = append(t.paths, path)
}

// drain returns the recorded paths and forgets them, so a second teardown
// does not try to remove the same directory twice.
func (t *tempDirTracker) drain() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	paths := t.paths
	t.paths = nil
	return paths
}

// registerTempDir records a directory created by `create temp dir` so the run
// removes it on teardown, including after a failed task.
func (ctx *ExecutionContext) registerTempDir(path string) {
	if ctx == nil || path == "" {
		return
	}
	if ctx.TempDirs == nil {
		ctx.TempDirs = &tempDirTracker{}
	}
	ctx.TempDirs.add(path)
}

// drainTempDirs returns the temp directories registered during the run and
// forgets them, so the teardown path removes each one exactly once.
func (ctx *ExecutionContext) drainTempDirs() []string {
	if ctx == nil || ctx.TempDirs == nil {
		return nil
	}
	return ctx.TempDirs.drain()
}

// withoutInterrupt runs fn with the run's interrupt context detached, so user
// cleanup (a finally block or an on drun teardown hook) still executes after
// Ctrl+C instead of failing the moment it starts a child process.
func (ctx *ExecutionContext) withoutInterrupt(fn func() error) error {
	if ctx == nil {
		return fn()
	}
	saved := ctx.InterruptContext
	ctx.InterruptContext = nil
	defer func() { ctx.InterruptContext = saved }()
	return fn()
}

// Implement interpolation.Context interface
func (ctx *ExecutionContext) GetParameters() map[string]*types.Value {
	if ctx == nil {
		return nil
	}
	return ctx.Parameters
}

func (ctx *ExecutionContext) GetVariables() map[string]string {
	if ctx == nil {
		return nil
	}
	return ctx.Variables
}

func (ctx *ExecutionContext) GetProject() interpolation.ProjectContext {
	if ctx == nil || ctx.Project == nil {
		return nil
	}
	return ctx.Project
}

func (ctx *ExecutionContext) GetCurrentFile() string {
	if ctx == nil {
		return ""
	}
	return ctx.CurrentFile
}

func (ctx *ExecutionContext) GetCurrentTask() string {
	if ctx == nil {
		return ""
	}
	return ctx.CurrentTask
}

// ProjectContext holds project-level configuration
type ProjectContext struct {
	IncludedTemplates map[string]*ast.TaskTemplateStatement     // namespaced templates: "docker.build"
	IncludedSettings  map[string]string                         // namespaced settings: "docker.api_url" - accessible via $globals.docker.api_url
	Settings          map[string]string                         // project settings (set key to value) - accessible via $globals.key
	Parameters        map[string]*ast.ProjectParameterStatement // project-level shared parameters - accessible via $params.key
	Snippets          map[string]*ast.SnippetStatement          // reusable code snippets
	HookManager       *hooks.Manager                            // lifecycle hooks manager
	ShellConfigs      map[string]*ast.PlatformShellConfig       // platform-specific shell configurations
	IncludedSnippets  map[string]*ast.SnippetStatement          // namespaced snippets: "docker.login-check"
	SCMRegistry       *ast.SCMRegistryStatement                 // project-level technology-oriented SCM registry
	GitPolicy         *statement.GitPolicy                      // project-level git policy
	IncludedTasks     map[string][]*ast.TaskStatement           // namespaced tasks: "docker.deploy"
	IncludedParams    map[string]*ast.ProjectParameterStatement // namespaced parameters: "docker.registry" - accessible via $params.docker.registry
	IncludedFiles     map[string]bool                           // track included files to prevent circular includes

	// CurrentCaughtError holds the error being handled while a catch clause
	// body executes, so a `rethrow` inside the body can re-raise the original
	// error with its message intact. Nil outside a catch body.
	Name                 string                      // project name
	Version              string                      // project version
	RequiredTools        []statement.ToolRequirement // project-level required tools
	RequiredToolTaskRefs []string                    // project-level task refs for inherited required tools
	ProvisioningSources  []string                    // ordered project-level provisioning catalogs
}

// Implement interpolation.ProjectContext interface
func (pc *ProjectContext) GetName() string {
	if pc == nil {
		return ""
	}
	return pc.Name
}

func (pc *ProjectContext) GetVersion() string {
	if pc == nil {
		return ""
	}
	return pc.Version
}

func (pc *ProjectContext) GetSettings() map[string]string {
	if pc == nil {
		return nil
	}
	return pc.Settings
}

func (pc *ProjectContext) GetParameters() any {
	if pc == nil {
		return nil
	}
	return pc.Parameters
}

// Implement includes.ProjectContext interface
func (pc *ProjectContext) GetIncludedFiles() map[string]bool {
	if pc == nil {
		return nil
	}
	return pc.IncludedFiles
}

func (pc *ProjectContext) GetIncludedSnippets() map[string]*ast.SnippetStatement {
	if pc == nil {
		return nil
	}
	return pc.IncludedSnippets
}

func (pc *ProjectContext) GetIncludedTemplates() map[string]*ast.TaskTemplateStatement {
	if pc == nil {
		return nil
	}
	return pc.IncludedTemplates
}

func (pc *ProjectContext) GetIncludedTasks() map[string][]*ast.TaskStatement {
	if pc == nil {
		return nil
	}
	return pc.IncludedTasks
}

func (pc *ProjectContext) GetIncludedSettings() map[string]string {
	if pc == nil {
		return nil
	}
	return pc.IncludedSettings
}

func (pc *ProjectContext) GetIncludedParams() map[string]*ast.ProjectParameterStatement {
	if pc == nil {
		return nil
	}
	return pc.IncludedParams
}
