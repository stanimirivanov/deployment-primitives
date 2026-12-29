package process

import (
	"errors"
	"syscall"
	"time"
)

// Wait independently of all three pipes. With a pidfd the leader can be
// reaped immediately without losing the right group for the final signal.
func wait(leader int) <-chan error {
	done := make(chan error, 1)
	go func() {
		var status syscall.WaitStatus
		_, err := syscall.Wait4(leader, &status, 0, nil)
		for err == syscall.EINTR {
			_, err = syscall.Wait4(leader, &status, 0, nil)
		}
		switch {
		case err != nil:
			done <- ErrCleanup
		case status.ExitStatus() != 0:
			done <- &ExitError{status}
		default:
			done <- nil
		}
	}()
	return done
}

// Start the cleanup clock at the first stop decision, even if unwinding
// descriptor borrows delays entry to the wait loop.
func (b *budget) terminate(g group, failure error) error {
	b.cleanupEnd = b.end
	if limit := time.Now().Add(b.end.Sub(b.cutoff)); limit.Before(b.end) {
		b.cleanupEnd = limit
	}
	if errno := g.signal(syscall.SIGKILL); errno != 0 && errno != syscall.ESRCH {
		return errors.Join(failure, ErrCleanup)
	}
	return failure
}

func supervise(b *budget, leader int, g group, p *pipes, s request, e *Evidence, failure error) ([]byte, error) {
	// Releasing borrowed descriptors can itself cross the cutoff.
	var events <-chan transfer
	var stdout []byte
	remaining := 0
	if failure == nil {
		if stop := b.check(); stop != nil {
			failure = b.terminate(g, stop)
		}
	}
	stopping := failure != nil
	until := b.cutoff
	if stopping {
		p.closeParent()
		until = b.cleanupEnd
	} else {
		events = p.exchange(s.stdin, s.MaxStdout, s.MaxStderr)
		remaining = 3
	}
	waited := wait(leader)
	timer := time.NewTimer(time.Until(until))
	defer timer.Stop()
	canceled := b.ctx.Done()
	for remaining > 0 || waited != nil {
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
			if err != ErrCleanup {
				e.Completed = Yes
				if err == nil {
					e.Executed = Yes
				}
			}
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
		if !time.Now().Before(b.cutoff) {
			failure = errors.Join(failure, b.timeout)
		}
		if failure != nil || b.ctx.Err() != nil {
			stopping = true
			failure = b.terminate(g, failure)
			timer.Reset(time.Until(b.cleanupEnd))
		}
	}
	if stopping && !g.gone(timer.C) {
		failure = errors.Join(failure, ErrCleanup)
	}
	return stdout, failure
}
