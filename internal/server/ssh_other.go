//go:build !linux

package server

import (
	"errors"
	"net"
	"net/http"
)

func ListenSSH(string, string, int, *http.Server, Dashboard) (net.Listener, error) {
	return nil, errors.New("SSH dashboard requires Linux")
}
