package engine

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/phillarmonic/drun/v2/internal/domain/statement"
	"github.com/phillarmonic/drun/v2/internal/shell"
)

// Domain: Variable Operations Execution
// This file contains executors for:
// - Variable declarations (let, set)
// - Variable transformations (uppercase, lowercase, trim, concat, split, replace, etc.)
// - Variable capture (from expressions and shell commands)

// executeVariable executes variable operation statements
func (e *Engine) executeVariable(varStmt *statement.Variable, ctx *ExecutionContext) error {
	switch varStmt.Operation {
	case "let":
		return e.executeLetStatement(varStmt, ctx)
	case "set":
		return e.executeSetStatement(varStmt, ctx)
	case "transform":
		return e.executeTransformStatement(varStmt, ctx)
	case "capture":
		return e.executeCaptureStatement(varStmt, ctx)
	case "capture_shell":
		return e.executeCaptureShellStatement(varStmt, ctx)
	default:
		return fmt.Errorf("unknown variable operation: %s", varStmt.Operation)
	}
}

// executeLetStatement executes "let variable = value" statements
func (e *Engine) executeLetStatement(varStmt *statement.Variable, ctx *ExecutionContext) error {
	// Interpolate the value if it contains braces (for builtin function calls)
	interpolatedValue := e.interpolateVariables(varStmt.Value, ctx)

	// Determine the variable name (namespace it if in an included snippet/task)
	varName := varStmt.Name
	if ctx.CurrentNamespace != "" {
		// Namespace the variable (e.g., docker.image)
		varName = ctx.CurrentNamespace + "." + varStmt.Name
	}

	// Store the variable in the context even in dry run for interpolation
	ctx.Variables[varName] = interpolatedValue

	if e.dryRun {
		_, _ = fmt.Fprintf(e.output, "[DRY RUN] Would set variable %s = %s\n", varName, interpolatedValue)
		return nil
	}

	if e.verbose {
		_, _ = fmt.Fprintf(e.output, "📝  Set variable %s = %s\n", varName, interpolatedValue)
	}

	return nil
}

// executeSetStatement executes "set variable to value" statements
func (e *Engine) executeSetStatement(varStmt *statement.Variable, ctx *ExecutionContext) error {
	// Interpolate the value if it contains braces (for builtin function calls)
	interpolatedValue := e.interpolateVariables(varStmt.Value, ctx)

	// Determine the variable name (namespace it if in an included snippet/task)
	varName := varStmt.Name
	if ctx.CurrentNamespace != "" {
		// Namespace the variable (e.g., docker.image)
		varName = ctx.CurrentNamespace + "." + varStmt.Name
	}

	// Store the variable in the context even in dry run for interpolation
	ctx.Variables[varName] = interpolatedValue

	if e.dryRun {
		_, _ = fmt.Fprintf(e.output, "[DRY RUN] Would set variable %s to %s\n", varName, interpolatedValue)
		return nil
	}

	if e.verbose {
		_, _ = fmt.Fprintf(e.output, "📝  Set variable %s to %s\n", varName, interpolatedValue)
	}

	return nil
}

// executeTransformStatement executes "transform variable with function args" statements
func (e *Engine) executeTransformStatement(varStmt *statement.Variable, ctx *ExecutionContext) error {
	// Determine the variable name (namespace it if in an included snippet/task)
	varName := varStmt.Name
	if ctx.CurrentNamespace != "" {
		varName = ctx.CurrentNamespace + "." + varStmt.Name
	}

	// Get the current value of the variable
	currentValue, exists := ctx.Variables[varName]
	if !exists {
		return fmt.Errorf("variable '%s' not found", varName)
	}

	// Apply the transformation function
	newValue, err := e.applyTransformation(currentValue, varStmt.Function, varStmt.Arguments, ctx)
	if err != nil {
		return fmt.Errorf("transformation failed: %w", err)
	}

	// Update the variable with the transformed value even in dry run for interpolation
	ctx.Variables[varName] = newValue

	if e.dryRun {
		_, _ = fmt.Fprintf(e.output, "[DRY RUN] Would transform variable %s with %s: %s -> %s\n",
			varName, varStmt.Function, currentValue, newValue)
		return nil
	}
	_, _ = fmt.Fprintf(e.output, "🔄  Transformed variable %s with %s: %s -> %s\n",
		varName, varStmt.Function, currentValue, newValue)

	return nil
}

// executeCaptureStatement executes "capture variable_name from expression" statements
func (e *Engine) executeCaptureStatement(varStmt *statement.Variable, ctx *ExecutionContext) error {
	// Evaluate the captured expression the same way let/set do: interpolate
	// variables and builtin calls so the stored value is the resolved text, not
	// the raw expression. A bare `now` source is the documented timing idiom
	// (`capture start from now`) and resolves to the `now` builtin's
	// epoch-seconds timestamp.
	value := varStmt.Value
	if strings.TrimSpace(value) == "now" {
		value = "{now}"
	}
	value = e.interpolateVariables(value, ctx)

	// Determine the variable name (namespace it if in an included snippet/task)
	varName := varStmt.Name
	if ctx.CurrentNamespace != "" {
		varName = ctx.CurrentNamespace + "." + varStmt.Name
	}

	// Store the captured value in the context
	ctx.Variables[varName] = value

	if e.dryRun {
		_, _ = fmt.Fprintf(e.output, "[DRY RUN] Would capture %s: %s\n",
			varName, value)
		return nil
	}

	if e.verbose {
		_, _ = fmt.Fprintf(e.output, "📥  Captured %s: %s\n",
			varName, value)
	}

	return nil
}

// executeCaptureShellStatement executes "capture from shell command as $variable" statements
func (e *Engine) executeCaptureShellStatement(varStmt *statement.Variable, ctx *ExecutionContext) error {
	// Interpolate variables in the command (value contains the shell command)
	command := e.interpolateVariables(varStmt.Value, ctx)

	// Execute the shell command
	shellOpts := e.getPlatformShellConfig(ctx)
	result, err := shell.Execute(command, shellOpts)
	if err != nil {
		return fmt.Errorf("failed to capture from shell command '%s': %w", command, err)
	}

	// Determine the variable name (namespace it if in an included snippet/task)
	varName := varStmt.Name
	if ctx.CurrentNamespace != "" {
		varName = ctx.CurrentNamespace + "." + varStmt.Name
	}

	// Store the captured output (trimmed)
	value := strings.TrimSpace(result.Stdout)
	ctx.Variables[varName] = value

	// A list capture keeps each output line as its own element, so spaces
	// inside a line survive iteration. The text form above stays available
	// for interpolation.
	if varStmt.CaptureList {
		if ctx.Lists == nil {
			ctx.Lists = make(map[string][]string)
		}
		ctx.Lists[varName] = splitCapturedLines(result.Stdout)
	}

	if e.dryRun {
		_, _ = fmt.Fprintf(e.output, "[DRY RUN] Would capture %s from shell: %s\n",
			varName, value)
		return nil
	}

	if e.verbose {
		if varStmt.CaptureList {
			_, _ = fmt.Fprintf(e.output, "📥  Captured %d lines in %s from shell\n",
				len(ctx.Lists[varName]), varName)
		} else {
			_, _ = fmt.Fprintf(e.output, "📥  Captured %s from shell: %s\n",
				varName, value)
		}
	}

	return nil
}

// splitCapturedLines turns captured stdout into one element per line. A
// trailing newline ends the last line instead of adding an empty element,
// and a CRLF terminator loses only its carriage return, so spaces inside a
// line are preserved exactly.
func splitCapturedLines(stdout string) []string {
	trimmed := strings.TrimRight(stdout, "\r\n")
	if trimmed == "" {
		return nil
	}

	lines := strings.Split(trimmed, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimSuffix(line, "\r")
	}
	return lines
}

// applyTransformation applies a transformation function to a value
func (e *Engine) applyTransformation(value, function string, args []string, ctx *ExecutionContext) (string, error) {
	// Interpolate arguments
	interpolatedArgs := make([]string, len(args))
	for i, arg := range args {
		interpolatedArgs[i] = e.interpolateVariables(arg, ctx)
	}

	switch function {
	case "uppercase":
		return strings.ToUpper(value), nil
	case "lowercase":
		return strings.ToLower(value), nil
	case "trim":
		return strings.TrimSpace(value), nil
	case "concat":
		if len(interpolatedArgs) > 0 {
			return value + interpolatedArgs[0], nil
		}
		return value, nil
	case "split":
		if len(interpolatedArgs) > 0 {
			parts := strings.Split(value, interpolatedArgs[0])
			return strings.Join(parts, "\n"), nil // Return as newline-separated for display
		}
		return value, nil
	case "replace":
		if len(interpolatedArgs) >= 2 {
			return strings.ReplaceAll(value, interpolatedArgs[0], interpolatedArgs[1]), nil
		}
		return value, nil
	case "join":
		if len(interpolatedArgs) > 0 {
			// Assume value is a newline-separated list
			parts := strings.Split(value, "\n")
			return strings.Join(parts, interpolatedArgs[0]), nil
		}
		return value, nil
	case "length":
		return strconv.Itoa(len(value)), nil
	case "slice":
		if len(interpolatedArgs) >= 2 {
			start, err1 := strconv.Atoi(interpolatedArgs[0])
			end, err2 := strconv.Atoi(interpolatedArgs[1])
			if err1 == nil && err2 == nil && start >= 0 && end <= len(value) && start <= end {
				return value[start:end], nil
			}
		}
		return value, nil
	default:
		return "", fmt.Errorf("unknown transformation function: %s", function)
	}
}
