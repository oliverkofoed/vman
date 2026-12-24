package server

import (
	"net"
	"os"
	"path/filepath"
	"testing"
)

const testOwner = "admin@example.com"

func TestForwardedUnixIdentity(t *testing.T) {
	ln, e := net.Listen("unix", filepath.Join(t.TempDir(), "test.sock"))
	if e != nil {
		t.Fatal(e)
	}
	defer ln.Close()
	c, e := net.Dial("unix", ln.Addr().String())
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	peer, e := ln.Accept()
	if e != nil {
		t.Fatal(e)
	}
	defer peer.Close()
	if unixLogin(peer, map[uint32]string{uint32(os.Getuid()): testOwner}) != testOwner || unixLogin(peer, nil) != "" {
		t.Fatal("unexpected UID mapping")
	}
}
