package secrets

import (
	"os"

	"golang.org/x/sys/windows"
)

// lockFile waits until this process has the file for itself
func lockFile(file *os.File) error {
	return windows.LockFileEx(windows.Handle(file.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK, 0, 1, 0, new(windows.Overlapped))
}
