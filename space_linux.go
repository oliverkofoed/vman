package main

import (
	"fmt"
	"golang.org/x/sys/unix"
	"os"
)

func freeBytes(dir string) (int64, error) {
	var fs unix.Statfs_t
	e := unix.Statfs(dir, &fs)
	return int64(fs.Bavail) * fs.Bsize, e
}
func preallocate(f *os.File, n int64) error {
	var st unix.Statfs_t
	if e := unix.Fstatfs(int(f.Fd()), &st); e != nil {
		return e
	}
	switch st.Type {
	case unix.EXT4_SUPER_MAGIC, unix.XFS_SUPER_MAGIC:
	default:
		return fmt.Errorf("filesystem cannot guarantee storage, choose thin explicitly")
	}
	if e := unix.Fallocate(int(f.Fd()), 0, 0, n); e != nil {
		return fmt.Errorf("cannot reserve disk: %w", e)
	}
	var info unix.Stat_t
	if e := unix.Fstat(int(f.Fd()), &info); e != nil {
		return e
	}
	if info.Blocks*512 < n {
		return fmt.Errorf("filesystem did not allocate the full disk")
	}
	return nil
}
