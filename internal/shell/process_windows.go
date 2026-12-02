//go:build windows

package shell

import (
	"errors"
	"os"
	"os/exec"
)

// configureProcessGroup makes a cancelled context stop the command together
// with every process it spawned.
//
// Windows has no POSIX process groups, and exec.CommandContext's default Cancel
// kills only the direct child. Drun runs each command through a shell, so the
// work that has to stop is usually a grandchild: killing the shell alone leaves
// the grandchild running with the output pipes still open, and shell.go drains
// those pipes before it calls Wait. A 150ms timeout would then appear to take
// as long as the command's own runtime. taskkill walks the tree by pid instead,
// which is the same mechanism Ctrl+C uses.
func configureProcessGroup(cmd *exec.Cmd) {
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		if err := terminateProcessTree(cmd.Process.Pid); err == nil {
			return nil
		}
		// taskkill reports a missing process as an error, so fall back to the
		// single-process kill and treat an already-exited child as success.
		err := cmd.Process.Kill()
		if err == nil || errors.Is(err, os.ErrProcessDone) {
			return nil
		}
		return err
	}
}
