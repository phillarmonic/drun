//go:build darwin || dragonfly || freebsd || illumos || linux || netbsd || openbsd

package secrets

import (
	"errors"
	"os"
	"syscall"
)

// lockFile waits until this process has the file for itself
func lockFile(file *os.File) error {
	for {
		err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX)
		if !errors.Is(err, syscall.EINTR) {
			return err
		}
	}
}
