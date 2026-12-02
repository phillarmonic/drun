//go:build !windows

package shell

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// configureProcessGroup starts the child as the leader of a new process group
// and makes a cancelled context kill that whole group.
//
// exec.CommandContext kills only the direct child by default, which leaves any
// grandchild it spawned running after an interrupt. A shell command such as
// `sh -c "server & wait"` would then keep the pipes open (Wait never returns)
// and outlive the run. Killing the negative pid signals every process in the
// group the child leads, so nothing is orphaned.
func configureProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		// Negating the pid targets the process group whose leader the child is.
		if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); err != nil {
			if errors.Is(err, os.ErrProcessDone) || errors.Is(err, syscall.ESRCH) {
				return nil
			}
			// Fall back to the single process when the group is already gone.
			return cmd.Process.Kill()
		}
		return nil
	}
}
