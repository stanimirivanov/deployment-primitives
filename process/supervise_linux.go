package process

import (
	"context"
	"errors"
	"os"
	"syscall"
	"time"
)

// Wait independently of all three pipes. With a pidfd the leader can be
// reaped immediately without losing the right group for the final signal.
func wait(leader *os.Process) <-chan error {
	done := make(chan error, 1)
	go func() {
		status, err := leader.Wait()
		switch {
		case err != nil:
			done <- ErrCleanup
		case !status.Success():
			done <- &ExitError{status.Sys().(syscall.WaitStatus)}
		default:
			done <- nil
		}
	}()
	return done
}

func supervise(ctx context.Context, leader *os.Process, g group, p *pipes, s Spec, end time.Time, timeout error) ([]byte, error) {
	events, waited := p.exchange(s), wait(leader)
	workUntil := end.Add(-s.Cleanup)
	timer := time.NewTimer(time.Until(workUntil))
	defer timer.Stop()

	var stdout []byte
	var failure error
	canceled := ctx.Done()
	stopping := false
	for remaining := 3; remaining > 0 || waited != nil; {
		select {
		case <-canceled:
			canceled = nil
		case event := <-events:
			remaining--
			if event.err != nil {
				failure = errors.Join(failure, event.err)
			}
			if event.stdout != nil {
				stdout = event.stdout
			}
		case err := <-waited:
			waited = nil
			failure = errors.Join(failure, err)
			if !stopping {
				failure = errors.Join(failure, g.afterLeader())
			}
		case <-timer.C:
			if stopping {
				p.closeParent()
				return nil, errors.Join(failure, ErrCleanup)
			}
		}

		if stopping {
			continue
		}
		// A ready pipe or the wait result can win a select against an expired timer.
		if !time.Now().Before(workUntil) {
			failure = errors.Join(failure, timeout)
		}
		if failure != nil || ctx.Err() != nil {
			stopping = true
			timer.Reset(min(time.Until(end), s.Cleanup))
			if errno := g.signal(syscall.SIGKILL); errno != 0 && errno != syscall.ESRCH {
				failure = errors.Join(failure, ErrCleanup)
			}
		}
	}
	if stopping && !g.gone(timer.C) {
		failure = errors.Join(failure, ErrCleanup)
	}
	return stdout, failure
}
