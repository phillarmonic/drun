//go:build !windows

package engine

import (
	"os"
	"syscall"
)

// raiseSignal re-raises a signal against this process after the default
// disposition has been restored, terminating the process the way a second
// Ctrl+C normally would.
func raiseSignal(sig os.Signal) {
	if s, ok := sig.(syscall.Signal); ok {
		_ = syscall.Kill(os.Getpid(), s)
	}
}
