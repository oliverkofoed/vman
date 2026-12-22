package main

import (
	"context"
	"fmt"
	"github.com/creack/pty"
	"github.com/gorilla/websocket"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"vman/internal/seed"
)

func provision(c seed.Config) {
	const state = "/etc/vman-init"
	switch read(state) {
	case "initializing":
		write(state, "failed", 0600)
		return
	case "":
	default:
		return
	}
	if !c.NoCloud {
		write(state, "ready", 0600)
		return
	}
	write(state, "initializing", 0600)
	const dir = "/var/lib/cloud/seed/nocloud/"
	if os.MkdirAll(dir, 0700) != nil {
		write(state, "failed", 0600)
		return
	}
	f, e := os.Open("/dev/vdc")
	if e != nil {
		write(state, "failed", 0600)
		return
	}
	meta, user, e := c.ReadNoCloud(f)
	f.Close()
	if e != nil {
		write(state, "failed", 0600)
		return
	}
	write(dir+"user-data", user, 0600)
	write(dir+"meta-data", meta, 0600)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	stages := [][]string{{"init", "--local"}, {"init"}, {"modules", "--mode=config"}, {"modules", "--mode=final"}}
	if strings.HasPrefix(user, "#cloud-config") {
		stages = append([][]string{{"schema", "--config-file", dir + "user-data"}}, stages...)
	}
	for _, args := range stages {
		cmd := exec.CommandContext(ctx, "cloud-init", args...)
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
		if err := cmd.Run(); err != nil {
			fmt.Println("cloud-init", args, err)
			write(state, "failed", 0600)
			return
		}
	}
	write(state, "ready", 0600)
}

var keyLock sync.Mutex

func installKeys(keys []string) error {
	keyLock.Lock()
	defer keyLock.Unlock()
	valid := map[string]bool{}
	var data strings.Builder
	for _, k := range keys {
		mark := seed.Revision([]string{k})
		valid[mark] = true
		fmt.Fprintf(&data, "environment=\"VMAN_KEY=%s\" %s\n", mark, k)
	}
	const dst = "/etc/ssh/vman_keys"
	if err := os.WriteFile(dst+".new", []byte(data.String()), 0600); err != nil {
		return err
	}
	if err := os.Rename(dst+".new", dst); err != nil {
		return err
	}
	// Only terminate guest sessions marked by sshd for a withdrawn VMAN grant.
	files, _ := filepath.Glob("/proc/[0-9]*/environ")
	for _, file := range files {
		env, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		for _, kv := range strings.Split(string(env), "\x00") {
			if mark, ok := strings.CutPrefix(kv, "VMAN_KEY="); ok && !valid[mark] {
				if pid := int(num(strings.Split(file, "/")[2])); pid > 1 && pid != os.Getpid() {
					// Close the authenticated transport as well as the shell so the
					// same SSH connection cannot open another channel after revocation.
					parent := parentPID(pid)
					if parent > 1 && parentPID(parent) > 1 {
						switch read(fmt.Sprintf("/proc/%d/comm", parent)) {
						case "sshd", "sshd-session":
							syscall.Kill(parent, syscall.SIGKILL)
						}
					}
					syscall.Kill(pid, syscall.SIGKILL)
				}
			}
		}
	}
	return os.WriteFile("/run/vman-revision", []byte(seed.Revision(keys)), 0600)
}

func parentPID(pid int) int {
	for _, line := range strings.Split(read(fmt.Sprintf("/proc/%d/status", pid)), "\n") {
		if s, ok := strings.CutPrefix(line, "PPid:"); ok {
			return int(num(strings.TrimSpace(s)))
		}
	}
	return 0
}

func terminal(w http.ResponseWriter, r *http.Request) {
	u := websocket.Upgrader{}
	ws, e := u.Upgrade(w, r, nil)
	if e != nil {
		return
	}
	defer ws.Close()
	ws.SetReadLimit(65536)
	cmd := exec.Command("/bin/bash", "-l")
	cmd.Dir = "/root"
	cmd.Env = []string{"HOME=/root", "USER=root", "TERM=xterm-256color", "SHELL=/bin/bash", "LANG=C.UTF-8", "PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"}
	f, e := pty.StartWithSize(cmd, &pty.Winsize{Rows: 24, Cols: 80})
	if e != nil {
		return
	}
	defer func() { f.Close(); cmd.Process.Kill(); cmd.Wait() }()
	go func() {
		defer ws.Close()
		buf := make([]byte, 16384)
		for {
			n, e := f.Read(buf)
			ws.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if e != nil || ws.WriteMessage(websocket.BinaryMessage, buf[:n]) != nil {
				return
			}
		}
	}()
	for {
		t, b, e := ws.ReadMessage()
		if e != nil {
			return
		}
		if t == websocket.BinaryMessage {
			if _, e = f.Write(b); e != nil {
				return
			}
		} else {
			var rows, cols uint16
			if _, e := fmt.Sscanf(string(b), "%d %d", &rows, &cols); e == nil && rows > 0 && cols > 0 && rows <= 500 && cols <= 1000 {
				pty.Setsize(f, &pty.Winsize{Rows: rows, Cols: cols})
			}
		}
	}
}
