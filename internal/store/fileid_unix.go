//go:build !windows

package store

import (
	"os"
	"syscall"
)

func fileUniqueID(_ string, info os.FileInfo) int64 {
	if st, ok := info.Sys().(*syscall.Stat_t); ok && st != nil {
		return int64(st.Ino)
	}
	return 0
}
