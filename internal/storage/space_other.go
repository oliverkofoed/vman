//go:build !linux

package storage

import (
	"errors"
	"io"
	"os"
)

func FreeBytes(dir string) (int64, error)   { return 1 << 60, nil }
func preallocate(f *os.File, n int64) error { return errors.New("guaranteed disks require Linux") }

func copyDisk(out *diskWriter, in *os.File) error { _, e := io.Copy(out, in); return e }

func reflink(out, in *os.File) bool { return false }
