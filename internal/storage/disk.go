package storage

import (
	"errors"
	"io"
	"os"
	"path/filepath"
)

func MakeDisk(src, dest string, size int64, policy string, allowSharing bool, headroom int64) (string, error) {
	in, e := os.Open(src)
	if e != nil {
		return "", e
	}
	defer in.Close()
	st, e := in.Stat()
	if e != nil {
		return "", e
	}
	if st.Size() > size {
		return "", errors.New("source exceeds target disk")
	}
	dir := filepath.Dir(dest)
	need := size
	if policy == "thin" {
		need = st.Size()
	}
	if err := checkHeadroom(dir, headroom+need); err != nil {
		return "", err
	}
	f, e := os.CreateTemp(dir, ".disk-")
	if e != nil {
		return "", e
	}
	defer f.Close()
	defer os.Remove(f.Name())
	method := "copy"
	if policy == "guaranteed" {
		// A regular buffered copy prevents shared extents from being introduced
		// by copy_file_range. Allocate the remaining space before committing.
		if e = preallocate(f, size); e != nil {
			return "", e
		}
		if _, e = io.Copy(struct{ io.Writer }{f}, struct{ io.Reader }{in}); e != nil {
			return "", e
		}
	} else if policy == "thin" {
		if allowSharing && reflink(f, in) {
			method = "reflink"
		} else if e = copyDisk(&diskWriter{file: f, headroom: headroom}, in); e != nil {
			return "", e
		}
	} else {
		return "", errors.New("unknown disk policy")
	}
	if e = f.Truncate(size); e != nil {
		return "", e
	}
	if e = f.Sync(); e != nil {
		return "", e
	}
	if e = f.Close(); e != nil {
		return "", e
	}
	d, e := os.Open(dir)
	if e != nil {
		return "", e
	}
	defer d.Close()
	if err := checkHeadroom(dir, headroom); err != nil {
		return "", err
	}
	if e = os.Rename(f.Name(), dest); e != nil {
		return "", e
	}
	return method, d.Sync()
}
