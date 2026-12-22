//go:build !linux

package main

import (
	"errors"
	"os"
)

func freeBytes(dir string) (int64, error)   { return 1 << 60, nil }
func preallocate(f *os.File, n int64) error { return errors.New("guaranteed disks require Linux") }
