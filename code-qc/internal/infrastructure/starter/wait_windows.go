package starter

import "syscall"

// waitExited waits until the process pid, a child of the engine, has
// exited, without closing the handle os keeps for it: Windows gives no
// running or unclosed process's id to another, so the handle opened here
// is that process's.
func waitExited(pid int) error {
	handle, err := syscall.OpenProcess(syscall.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return err
	}
	defer func() { _ = syscall.CloseHandle(handle) }()
	if _, err := syscall.WaitForSingleObject(handle, syscall.INFINITE); err != nil {
		return err
	}
	return nil
}
