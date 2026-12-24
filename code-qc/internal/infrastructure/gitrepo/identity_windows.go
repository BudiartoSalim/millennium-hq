//go:build windows

package gitrepo

import (
	"fmt"
	"syscall"
)

// fileIdentity is the volume serial number and file index of the file or
// folder path leads to, as Windows reports them for an open handle. The
// handle is opened for no access, so nothing is read, and with backup
// semantics, which a folder needs.
func fileIdentity(path string) (fileID, error) {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return fileID{}, fmt.Errorf("identify %s: %w", path, err)
	}
	share := uint32(syscall.FILE_SHARE_READ | syscall.FILE_SHARE_WRITE | syscall.FILE_SHARE_DELETE)
	handle, err := syscall.CreateFile(name, 0, share, nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return fileID{}, fmt.Errorf("identify %s: %w", path, err)
	}
	defer syscall.CloseHandle(handle)
	var info syscall.ByHandleFileInformation
	if err := syscall.GetFileInformationByHandle(handle, &info); err != nil {
		return fileID{}, fmt.Errorf("identify %s: %w", path, err)
	}
	return knownID(path, uint64(info.VolumeSerialNumber), uint64(info.FileIndexHigh)<<32|uint64(info.FileIndexLow))
}
