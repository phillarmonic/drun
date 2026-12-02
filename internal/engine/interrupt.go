package engine

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"sync"
	"syscall"
)

// InterruptError reports that a run was stopped by an operating-system signal.
// It carries the signal so the CLI can exit with the conventional status for an
// interrupted process (128+signal) instead of a generic failure.
type InterruptError struct {
	Signal os.Signal
	Cause  error
}

func (e *InterruptError) Error() string {
	if e.Cause != nil {
		return fmt.Sprintf("interrupted by %s: %v", e.Signal, e.Cause)
	}
	return fmt.Sprintf("interrupted by %s", e.Signal)
}

func (e *InterruptError) Unwrap() error { return e.Cause }

// ExitCode returns the conventional shell status for a process stopped by a
// signal: 130 for SIGINT, 143 for SIGTERM.
func (e *InterruptError) ExitCode() int {
	if sig, ok := e.Signal.(syscall.Signal); ok {
		return 128 + int(sig)
	}
	return 130
}

// runSignals owns the interrupt context for one engine run. The context is
// cancelled by the first SIGINT or SIGTERM; the signal that cancelled it is
// kept so the run can report its exit status.
type runSignals struct {
	ctx      context.Context
	received os.Signal
	cancel   context.CancelFunc
	ch       chan os.Signal
	done     chan struct{}
	stopOnce sync.Once
	mu       sync.Mutex
}

// newRunSignals starts listening for SIGINT and SIGTERM. A second signal
// restores the default disposition and re-raises it, so a child that refuses to
// die cannot make Ctrl+C unusable.
func newRunSignals() *runSignals {
	ctx, cancel := context.WithCancel(context.Background())
	r := &runSignals{
		ctx:    ctx,
		cancel: cancel,
		ch:     make(chan os.Signal, 2),
		done:   make(chan struct{}),
	}

	signal.Notify(r.ch, os.Interrupt, syscall.SIGTERM)

	go func() {
		for {
			select {
			case received := <-r.ch:
				r.mu.Lock()
				first := r.received == nil
				if first {
					r.received = received
				}
				r.mu.Unlock()

				if first {
					r.cancel()
					continue
				}

				// The run already had its chance to clean up.
				signal.Stop(r.ch)
				raiseSignal(received)
				return
			case <-r.done:
				return
			}
		}
	}()

	return r
}

// Context returns the context cancelled when the run is interrupted.
func (r *runSignals) Context() context.Context { return r.ctx }

// Signal returns the signal that interrupted the run, or nil when it was not
// interrupted.
func (r *runSignals) Signal() os.Signal {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.received
}

// Stop releases the signal handler. It is safe to call more than once.
func (r *runSignals) Stop() {
	r.stopOnce.Do(func() {
		signal.Stop(r.ch)
		close(r.done)
		r.cancel()
	})
}

// shellContext returns the run's interrupt context for a shell child. It is nil
// outside an engine run and while cleanup runs, which leaves the child on the
// default (uninterruptible) path.
func shellContext(ctx *ExecutionContext) context.Context {
	if ctx == nil {
		return nil
	}
	return ctx.InterruptContext
}
