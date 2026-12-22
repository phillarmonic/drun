//go:build !(darwin || dragonfly || freebsd || illumos || linux || netbsd || openbsd || windows)

package secrets

import "os"

// lockFile does nothing, because this platform has no file locks
func lockFile(*os.File) error { return nil }
