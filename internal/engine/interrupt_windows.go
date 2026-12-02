//go:build windows

package engine

import "os"

// raiseSignal has no Windows equivalent to re-raising an interrupt, so a second
// Ctrl+C exits with the conventional interrupt status instead.
func raiseSignal(_ os.Signal) {
	os.Exit(130)
}
