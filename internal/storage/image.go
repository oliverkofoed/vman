package storage

import (
	"bufio"
	"compress/gzip"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

func Materialize(path string, src io.Reader, sha string, limit, headroom int64) (int64, error) {
	f, e := os.CreateTemp(filepath.Dir(path), ".incoming-")
	if e != nil {
		return 0, e
	}
	defer os.Remove(f.Name())
	defer f.Close()
	r := bufio.NewReader(src)
	prefix, _ := r.Peek(2)
	var data io.Reader = r
	if string(prefix) == "\x1f\x8b" {
		z, e := gzip.NewReader(r)
		if e != nil {
			return 0, e
		}
		defer z.Close()
		data = z
	}
	h := sha256.New()
	n, e := io.Copy(io.MultiWriter(&diskWriter{file: f, headroom: headroom}, h), io.LimitReader(data, limit+1))
	if e != nil {
		return 0, e
	}
	if n > limit {
		return 0, errors.New("image exceeds size or disk limit")
	}
	if sha != "" && fmt.Sprintf("%x", h.Sum(nil)) != sha {
		return 0, errors.New("uncompressed SHA-256 mismatch")
	}
	var sig [2]byte
	if _, e = f.ReadAt(sig[:], 1080); e != nil || sig != [2]byte{0x53, 0xef} || n%512 != 0 {
		return 0, errors.New("expected a raw ext4 filesystem")
	}
	if e = f.Sync(); e != nil {
		return 0, e
	}
	if e = f.Close(); e != nil {
		return 0, e
	}
	if e = checkHeadroom(filepath.Dir(path), headroom); e != nil {
		return 0, e
	}
	return n, os.Rename(f.Name(), path)
}
