//go:build windows

package shell

import "os/exec"

// configureProcessGroup is a no-op on Windows. Ctrl+C handling there already
// terminates the child process tree through taskkill (see signal_windows.go),
// and Windows has no POSIX process groups to assign.
func configureProcessGroup(_ *exec.Cmd) {}
