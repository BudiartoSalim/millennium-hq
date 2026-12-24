package starter

import (
	"errors"
	"syscall"
)

// waitExited waits until the process pid, a child of the engine, has
// exited, without reaping it: a kqueue event on its exit, since macOS's
// waitid returns for a stopped process too. A process that has exited
// already cannot be watched (ESRCH): only Wait reaps it, so it is a
// zombie, which is what waitExited waits for.
func waitExited(pid int) error {
	queue, err := syscall.Kqueue()
	if err != nil {
		return err
	}
	defer func() { _ = syscall.Close(queue) }()
	var exit syscall.Kevent_t
	syscall.SetKevent(&exit, pid, syscall.EVFILT_PROC, syscall.EV_ADD|syscall.EV_ONESHOT)
	exit.Fflags = syscall.NOTE_EXIT
	if _, err := syscall.Kevent(queue, []syscall.Kevent_t{exit}, nil, nil); err != nil {
		if errors.Is(err, syscall.ESRCH) {
			return nil
		}
		return err
	}
	events := make([]syscall.Kevent_t, 1)
	for {
		n, err := syscall.Kevent(queue, nil, events, nil)
		switch {
		case errors.Is(err, syscall.EINTR):
		case err != nil:
			return err
		case n > 0:
			return nil
		}
	}
}
