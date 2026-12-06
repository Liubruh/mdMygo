//go:build !windows

package pdfengine

import "os"

func replaceFileAtomic(tmpPath, dstPath string) error {
	return os.Rename(tmpPath, dstPath)
}
