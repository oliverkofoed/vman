package storage

import (
	"errors"
	"io"
	"os"
	"path/filepath"
)

// Recheck physical headroom outside the manager lock when a queued worker
// starts and before committing a staged file. Other host processes can write
// to the same filesystem while VMAN is copying data.
func checkHeadroom(dir string, minimum int64) error {
	free, err := FreeBytes(dir)
	if err != nil || free < minimum {
		return ErrDiskPressure
	}
	return nil
}

var ErrDiskPressure = errors.New("insufficient free disk after host reserve and safety margin")

// During long uploads, extraction and sparse copies, recheck free space at
// least every 32 MiB. Guaranteed disks already own their preallocated extents.
type diskWriter struct {
	file                *os.File
	headroom, remaining int64
}

func (w *diskWriter) Write(b []byte) (int, error) {
	if int64(len(b)) > w.remaining {
		free, err := FreeBytes(filepath.Dir(w.file.Name()))
		if err != nil || free-w.headroom < int64(len(b)) {
			return 0, ErrDiskPressure
		}
		w.remaining = min(free-w.headroom, 32<<20)
	}
	n, err := w.file.Write(b)
	w.remaining -= int64(n)
	return n, err
}

func NewWriter(f *os.File, headroom int64) io.Writer { return &diskWriter{file: f, headroom: headroom} }
