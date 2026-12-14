//go:build !windows

package annotstore

import (
	"fmt"
	"os"
	"syscall"
)

func platformFileID(path string) (string, error) {
	st, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	sys, ok := st.Sys().(*syscall.Stat_t)
	if !ok || sys == nil {
		return "", fmt.Errorf("stat sys unavailable")
	}
	if sys.Ino == 0 {
		return "", fmt.Errorf("zero inode unavailable")
	}
	return fmt.Sprintf("unix:%d:%d", sys.Dev, sys.Ino), nil
}

func replaceFileAtomic(tmpPath, dstPath string) error {
	return os.Rename(tmpPath, dstPath)
}
