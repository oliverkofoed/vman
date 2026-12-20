package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

type loginKey struct{}

// The SSH server opens the forwarded connection as the authenticated Unix
// user. Only kernel-reported credentials may select a VMAN account.
func unixLogin(conn net.Conn, identities map[uint32]string) string {
	c, ok := conn.(*net.UnixConn)
	if !ok {
		return ""
	}
	raw, err := c.SyscallConn()
	if err != nil {
		return ""
	}
	var login string
	err = raw.Control(func(fd uintptr) {
		cred, e := unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
		if e == nil {
			login = identities[cred.Uid]
		}
	})
	if err != nil {
		return ""
	}
	return login
}

func sshListener(path, mapping string, port int, srv *http.Server, s *Manager) (net.Listener, error) {
	if !filepath.IsAbs(path) {
		return nil, errors.New("SSH socket requires an absolute path")
	}
	dir := filepath.Dir(path)
	resolved, e := filepath.EvalSymlinks(dir)
	if e != nil || resolved != dir {
		return nil, errors.New("invalid socket directory")
	}
	st, e := os.Stat(dir)
	if e != nil || st.Sys().(*syscall.Stat_t).Uid != 0 || st.Mode().Perm()&0022 != 0 {
		return nil, errors.New("socket directory must be root-owned and protected against writes by other users")
	}
	ids := map[uint32]string{}
	for _, pair := range strings.Split(mapping, ",") {
		name, email, ok := strings.Cut(pair, "=")
		if !ok || name == "" || !strings.Contains(email, "@") {
			return nil, errors.New("set --ssh-accounts to user=login@example.com pairs")
		}
		u, e := user.Lookup(name)
		if e != nil {
			return nil, e
		}
		n, e := strconv.ParseUint(u.Uid, 10, 32)
		if e != nil {
			return nil, e
		}
		if _, ok := ids[uint32(n)]; ok {
			return nil, fmt.Errorf("duplicate SSH user %s", name)
		}
		ids[uint32(n)] = email
	}
	if st, e := os.Lstat(path); e == nil {
		if st.Mode()&os.ModeSocket == 0 || st.Sys().(*syscall.Stat_t).Uid != 0 {
			return nil, errors.New("refusing to replace existing file")
		}
		conn, err := net.Dial("unix", path)
		if err == nil {
			conn.Close()
			return nil, errors.New("socket in use")
		}
		if !errors.Is(err, syscall.ECONNREFUSED) {
			return nil, err
		}
		if e = os.Remove(path); e != nil {
			return nil, e
		}
	}
	ln, e := net.Listen("unix", path)
	if e != nil {
		return nil, e
	}
	srv.ConnContext = func(ctx context.Context, c net.Conn) context.Context {
		return context.WithValue(ctx, loginKey{}, unixLogin(c, ids))
	}
	login := func(r *http.Request) string { v, _ := r.Context().Value(loginKey{}).(string); return v }
	srv.Handler = dashboardHandler(s, "http", "127.0.0.1:"+strconv.Itoa(port), login, true)
	// The socket stays owned by root. Every request, including bearer API
	// traffic, passes the UID allowlist before it reaches the dashboard.
	if e = os.Chmod(path, 0666); e != nil {
		ln.Close()
		return nil, e
	}
	return ln, nil
}
