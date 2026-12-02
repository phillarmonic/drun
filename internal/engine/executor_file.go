package engine

import (
	"fmt"
	"os"
	"time"

	"github.com/phillarmonic/drun/v2/internal/domain/statement"
	"github.com/phillarmonic/drun/v2/internal/fileops"
)

// Domain: File Operations Execution
// This file contains executors for:
// - File operations (create, delete, copy, move)

// executeFile executes a file operation statement
func (e *Engine) executeFile(fileStmt *statement.File, ctx *ExecutionContext) error {
	// `create temp dir` makes a unique directory instead of naming a path in
	// the script, so it bypasses the generic file operation below.
	if fileStmt.Action == "temp_dir" {
		return e.executeCreateTempDir(fileStmt, ctx)
	}

	// Interpolate variables in paths and content
	target := expandFilesystemPath(e.interpolateVariables(fileStmt.Target, ctx))
	source := expandFilesystemPath(e.interpolateVariables(fileStmt.Source, ctx))
	content := e.interpolateVariables(fileStmt.Content, ctx)

	replacements := make(map[string]string, len(fileStmt.Replacements))
	for oldValue, newValue := range fileStmt.Replacements {
		resolvedOld := e.interpolateVariables(oldValue, ctx)
		resolvedNew := e.interpolateVariables(newValue, ctx)
		replacements[resolvedOld] = resolvedNew
	}

	// Create file operation
	op := &fileops.FileOperation{
		Type:         fileStmt.Action,
		Target:       target,
		Source:       source,
		Content:      content,
		Mode:         fileStmt.Mode,
		IsDir:        fileStmt.IsDir,
		Replacements: replacements,
	}

	if e.dryRun {
		result, err := op.Execute(true) // dry run
		if err != nil {
			_, _ = fmt.Fprintf(e.output, "❌  File operation failed: %v\n", err)
			return err
		}
		_, _ = fmt.Fprintf(e.output, "📁 %s\n", result.Message)
		if fileStmt.Action == "replace" && len(replacements) > 0 {
			for oldValue, newValue := range replacements {
				_, _ = fmt.Fprintf(e.output, "    - %s → %s\n", oldValue, newValue)
			}
		}
		if fileStmt.CaptureVar != "" {
			label := "file content"
			placeholder := "[DRY RUN] file content"
			if fileStmt.Action == "readlink" {
				label = "link target"
				placeholder = "[DRY RUN] link target"
			}
			_, _ = fmt.Fprintf(e.output, "[DRY RUN] Would capture %s in variable '%s'\n", label, fileStmt.CaptureVar)
			// Set a placeholder value for the captured variable in dry-run mode
			ctx.Variables[fileStmt.CaptureVar] = placeholder
		}
		return nil
	}

	// Handle special actions that need preprocessing
	switch fileStmt.Action {
	case "backup":
		if target == "" {
			// Generate default backup name with timestamp
			timestamp := time.Now().Format("2006-01-02-15-04-05")
			target = source + ".backup-" + timestamp
		}
		op.Target = target
		op.Type = "copy" // Backup is essentially a copy operation
	case "check_exists":
		kind := "File"
		exists := e.fileExists(target, ctx)
		if fileStmt.IsDir {
			kind = "Directory"
			exists = e.dirExists(target, ctx)
		}
		if exists {
			_, _ = fmt.Fprintf(e.output, "✅  %s exists: %s\n", kind, target)
		} else {
			_, _ = fmt.Fprintf(e.output, "❌  %s does not exist: %s\n", kind, target)
		}
		return nil
	case "get_size":
		// Get file size
		size, err := e.getFileSize(target, ctx)
		if err != nil {
			_, _ = fmt.Fprintf(e.output, "❌  Failed to get file size: %v\n", err)
			return err
		}
		_, _ = fmt.Fprintf(e.output, "📏 File size: %s (%d bytes)\n", target, size)
		return nil
	}

	// Show what we're about to do
	switch fileStmt.Action {
	case "create":
		if fileStmt.IsDir {
			_, _ = fmt.Fprintf(e.output, "📁 Creating directory: %s\n", target)
		} else {
			_, _ = fmt.Fprintf(e.output, "📄 Creating file: %s\n", target)
		}
	case "copy":
		_, _ = fmt.Fprintf(e.output, "📋 Copying: %s → %s\n", source, target)
	case "move":
		_, _ = fmt.Fprintf(e.output, "🚚 Moving: %s → %s\n", source, target)
	case "delete":
		if fileStmt.IsDir {
			_, _ = fmt.Fprintf(e.output, "🗑️  Deleting directory: %s\n", target)
		} else {
			_, _ = fmt.Fprintf(e.output, "🗑️  Deleting file: %s\n", target)
		}
	case "read":
		_, _ = fmt.Fprintf(e.output, "📖 Reading file: %s\n", target)
	case "readlink":
		_, _ = fmt.Fprintf(e.output, "🔗  Reading link: %s\n", target)
	case "write":
		_, _ = fmt.Fprintf(e.output, "✏️  Writing to file: %s\n", target)
	case "append":
		_, _ = fmt.Fprintf(e.output, "➕ Appending to file: %s\n", target)
	case "backup":
		_, _ = fmt.Fprintf(e.output, "💾 Backing up: %s → %s\n", source, target)
	case "replace":
		_, _ = fmt.Fprintf(e.output, "🔁  Replacing content in: %s\n", target)
	case "symlink":
		_, _ = fmt.Fprintf(e.output, "🔗  Linking: %s → %s\n", target, source)
	}

	// Execute the file operation
	result, err := op.Execute(false)
	if err != nil {
		_, _ = fmt.Fprintf(e.output, "❌  File operation failed: %v\n", err)
		return err
	}

	// Handle capture for actions that read a value out of the filesystem
	if fileStmt.CaptureVar != "" {
		switch fileStmt.Action {
		case "read":
			ctx.Variables[fileStmt.CaptureVar] = result.Content
			_, _ = fmt.Fprintf(e.output, "📦  Captured file content in variable '%s' (%d bytes)\n",
				fileStmt.CaptureVar, len(result.Content))
		case "readlink":
			ctx.Variables[fileStmt.CaptureVar] = result.Content
			_, _ = fmt.Fprintf(e.output, "📦  Captured link target in variable '%s'\n",
				fileStmt.CaptureVar)
		}
	}

	// Show success message
	if result.Success {
		_, _ = fmt.Fprintf(e.output, "✅  %s\n", result.Message)
	} else {
		_, _ = fmt.Fprintf(e.output, "⚠️  %s\n", result.Message)
	}

	if fileStmt.Action == "replace" && len(replacements) > 0 {
		for oldValue, newValue := range replacements {
			_, _ = fmt.Fprintf(e.output, "    - %s → %s\n", oldValue, newValue)
		}
	}

	return nil
}

// executeCreateTempDir creates a unique directory under the operating
// system's temp directory, captures its path, and registers it so the run
// removes it on teardown. A script does not have to clean up after itself.
func (e *Engine) executeCreateTempDir(fileStmt *statement.File, ctx *ExecutionContext) error {
	if e.dryRun {
		const placeholder = "[DRY RUN] temp directory"
		ctx.Variables[fileStmt.CaptureVar] = placeholder
		_, _ = fmt.Fprintf(e.output, "[DRY RUN] Would create a temp directory in variable '%s'\n", fileStmt.CaptureVar)
		return nil
	}

	dir, err := os.MkdirTemp("", "drun-")
	if err != nil {
		_, _ = fmt.Fprintf(e.output, "❌  Failed to create temp directory: %v\n", err)
		return err
	}

	ctx.registerTempDir(dir)
	ctx.Variables[fileStmt.CaptureVar] = dir
	_, _ = fmt.Fprintf(e.output, "📁 Created temp directory: %s\n", dir)
	_, _ = fmt.Fprintf(e.output, "📦  Captured temp directory in variable '%s'\n", fileStmt.CaptureVar)

	return nil
}

// removeTempDirs deletes every directory `create temp dir` made during the
// run. A removal failure is reported without replacing the run's own result.
func (e *Engine) removeTempDirs(ctx *ExecutionContext) {
	for _, dir := range ctx.drainTempDirs() {
		if err := os.RemoveAll(dir); err != nil {
			_, _ = fmt.Fprintf(e.output, "⚠️  failed to remove temp directory %s: %v\n", dir, err)
		}
	}
}
