//go:build !linux

package main

import (
	"errors"
	"net"
	"net/http"
)

func sshListener(string, string, int, *http.Server, *Manager) (net.Listener, error) {
	return nil, errors.New("SSH dashboard requires Linux")
}
