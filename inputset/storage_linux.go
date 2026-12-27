package inputset

import (
	"os"
	"syscall"
)

// O_TMPFILE creates an unnamed inode. O_EXCL prevents linking it later.
// Only this descriptor can write. Closing it (including on process exit)
// discards even a partially staged set without a pathname cleanup window.
func newSnapshot() (*os.File, error) {
	const oTmpfile = 0x400000 | syscall.O_DIRECTORY
	return os.OpenFile(os.TempDir(), oTmpfile|os.O_EXCL|os.O_RDWR, 0400)
}
