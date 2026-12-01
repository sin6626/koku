//go:build windows

package store

import (
	"os"
	"syscall"
)

func fileUniqueID(path string, _ os.FileInfo) int64 {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0
	}
	h, err := syscall.CreateFile(
		p,
		0, // metadata-only query avoids sharing conflicts with active writers
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE,
		nil,
		syscall.OPEN_EXISTING,
		syscall.FILE_ATTRIBUTE_NORMAL,
		0,
	)
	if err != nil {
		return 0
	}
	defer syscall.CloseHandle(h)

	var fi syscall.ByHandleFileInformation
	if err := syscall.GetFileInformationByHandle(h, &fi); err != nil {
		return 0
	}
	id := (uint64(fi.FileIndexHigh) << 32) | uint64(fi.FileIndexLow)
	return int64(id)
}
