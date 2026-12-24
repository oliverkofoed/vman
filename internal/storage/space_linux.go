package storage

import (
	"fmt"
	"io"
	"os"

	"golang.org/x/sys/unix"
)

func FreeBytes(dir string) (int64, error) {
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

// Reflinks keep snapshots cheap on Btrfs and XFS. The fallback preserves
// holes in disks on other filesystems without interpreting guest metadata.
func reflink(out, in *os.File) bool { return unix.IoctlFileClone(int(out.Fd()), int(in.Fd())) == nil }
func copyDisk(out *diskWriter, in *os.File) error {
	st, err := in.Stat()
	if err != nil {
		return err
	}
	var pos int64
	for pos < st.Size() {
		start, e := unix.Seek(int(in.Fd()), pos, unix.SEEK_DATA)
		if e == unix.ENXIO {
			break
		}
		if e == unix.EINVAL {
			_, err := io.Copy(out, io.NewSectionReader(in, 0, st.Size()))
			return err
		}
		if e != nil {
			return e
		}
		end, e := unix.Seek(int(in.Fd()), start, unix.SEEK_HOLE)
		if e != nil {
			return e
		}
		if _, e = out.file.Seek(start, io.SeekStart); e != nil {
			return e
		}
		if _, e = io.CopyN(out, io.NewSectionReader(in, start, end-start), end-start); e != nil {
			return e
		}
		pos = end
	}
	return out.file.Truncate(st.Size())
}
