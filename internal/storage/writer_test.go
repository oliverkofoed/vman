package storage

import (
	"errors"
	"os"
	"testing"
)

func TestDiskWriterPreservesHeadroom(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "stage")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	w := diskWriter{file: f, headroom: 1 << 60}
	if n, err := w.Write([]byte("data")); n != 0 || !errors.Is(err, ErrDiskPressure) {
		t.Fatalf("wrote %d bytes: %v", n, err)
	}
	w.headroom = 0
	if n, err := w.Write([]byte("data")); n != 4 || err != nil {
		t.Fatalf("wrote %d bytes: %v", n, err)
	}
}
