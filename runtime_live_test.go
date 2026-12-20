//go:build linux

package main

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

// Uses a disposable machine directory with the Debian catalog and an absolute
// path to a built VMAN. No public listener or real account credentials.
func TestRuntimeKVM(t *testing.T) {
	dir, exe := os.Getenv("VMAN_RESTART_TEST"), os.Getenv("VMAN_TEST_BINARY")
	if dir == "" || exe == "" {
		t.Skip("requires disposable VMAN_RESTART_TEST and VMAN_TEST_BINARY")
	}
	if _, err := os.Stat(dir + "/vman.db"); !os.IsNotExist(err) {
		t.Fatal("requires a fresh machine directory")
	}
	start := func(args ...string) *exec.Cmd {
		c := exec.Command(exe, args...)
		c.Stderr = os.Stderr
		if e := c.Start(); e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() {
			if c.ProcessState == nil {
				c.Process.Signal(syscall.SIGTERM)
				c.Wait()
			}
		})
		return c
	}
	runtime := func() *exec.Cmd {
		c := start("runtime", "--dir", dir)
		for i := 0; i < 100; i++ {
			if conn, e := net.Dial("unix", dir+"/runtime.sock"); e == nil {
				conn.Close()
				return c
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatal("runtime did not start")
		return nil
	}
	proc := runtime()
	sock := filepath.Join(dir, "dashboard.sock")
	api := http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", sock)
	}}}
	status := func() (v VM, ok bool) {
		req, _ := http.NewRequest("GET", "http://127.0.0.1:8443/v1/state", nil)
		req.Header.Set("X-VMAN", "1")
		res, e := api.Do(req)
		if e != nil {
			return
		}
		defer res.Body.Close()
		var state State
		if res.StatusCode != 200 || json.NewDecoder(res.Body).Decode(&state) != nil {
			return
		}
		if len(state.VMs) > 0 {
			v = state.VMs[0]
		}
		return v, true
	}
	controller := func() *exec.Cmd {
		c := start("serve", "--external-runtime", "--dir", dir, "--owner", testOwner, "--ssh-socket", sock, "--ssh-accounts", "root="+testOwner)
		for i := 0; i < 100; i++ {
			if _, ok := status(); ok {
				return c
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatal("controller did not start")
		return nil
	}
	stop := func(c *exec.Cmd) {
		if e := c.Process.Signal(syscall.SIGTERM); e != nil {
			t.Fatal(e)
		}
		if e := c.Wait(); e != nil {
			t.Fatal(e)
		}
	}
	action := func(q Action) {
		b, _ := json.Marshal(q)
		req, _ := http.NewRequest("POST", "http://127.0.0.1:8443/v1/action", strings.NewReader(string(b)))
		req.Header.Set("X-VMAN", "1")
		req.Header.Set("Content-Type", "application/json")
		res, e := api.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer res.Body.Close()
		if res.StatusCode != 200 {
			var data any
			json.NewDecoder(res.Body).Decode(&data)
			t.Fatalf("action %s %d %v", q.Op, res.StatusCode, data)
		}
	}
	wait := func(phase string) VM {
		for i := 0; i < 75; i++ {
			if v, ok := status(); ok {
				if v.Phase == phase {
					return v
				}
				if v.Phase == "failed" {
					t.Fatal(v.Problem)
				}
			}
			time.Sleep(time.Second)
		}
		t.Fatalf("did not become %s", phase)
		return VM{}
	}
	_, key, _ := ed25519.GenerateKey(nil)
	signer, _ := ssh.NewSignerFromKey(key)
	manager := controller()
	action(Action{Op: "create", Name: "restart-test", Image: "debian-stable", SSHPublicKey: string(ssh.MarshalAuthorizedKey(signer.PublicKey())), Resources: Resources{1, 1, 4}, TTL: "10m"})
	v := wait("running")
	stop(manager)
	connect := func() *ssh.Client {
		// Exercise the runtime during a controller outage. The next controller
		// takes a new session, existing TCP streams must keep flowing.
		rc := runtimeClient{path: dir + "/runtime.sock"}
		list, _, e := rc.call(context.Background(), runtimeRequest{Op: "attach-v1"})
		if e != nil || len(list.Running) != 1 {
			t.Fatal("guest missing", e)
		}
		rc.session = list.Session
		conn, e := rc.guest(v.ID).Dial(context.Background(), 22)
		if e != nil {
			t.Fatal(e)
		}
		conn.SetDeadline(time.Now().Add(90 * time.Second))
		pub, _, _, _, e := ssh.ParseAuthorizedKey([]byte(v.HostKey))
		if e != nil {
			t.Fatal(e)
		}
		c, ch, requests, e := ssh.NewClientConn(conn, "guest:22", &ssh.ClientConfig{User: "root", HostKeyAlgorithms: []string{pub.Type()}, HostKeyCallback: ssh.FixedHostKey(pub), Auth: []ssh.AuthMethod{ssh.PublicKeys(signer)}})
		if e != nil {
			t.Fatal(e)
		}
		return ssh.NewClient(c, ch, requests)
	}
	shell := func(client *ssh.Client, cmd string) string {
		sh, e := client.NewSession()
		if e != nil {
			t.Fatal(e)
		}
		defer sh.Close()
		b, e := sh.Output(cmd)
		if e != nil {
			t.Fatal(e)
		}
		return strings.TrimSpace(string(b))
	}
	sshClient := connect()
	defer sshClient.Close()
	bootID := shell(sshClient, "echo saved >/root/marker && cat /proc/sys/kernel/random/boot_id")
	manager = controller()
	if wait("running").Started != v.Started {
		t.Fatal("uptime reset")
	}
	if e := manager.Process.Kill(); e != nil {
		t.Fatal(e)
	}
	manager.Wait()
	manager = controller()
	if wait("running").Started != v.Started || shell(sshClient, "cat /proc/sys/kernel/random/boot_id") != bootID {
		t.Fatal("VM restarted")
	}
	t.Log("same SSH connection and guest boot ID across controller crash and reattach")
	stop(manager)
	sshClient.Close()
	stop(proc)
	proc = runtime()
	manager = controller()
	if wait("running").HostKey != v.HostKey {
		t.Fatal("host key changed")
	}
	stop(manager)
	fresh := connect()
	if shell(fresh, "cat /root/marker") != "saved" || shell(fresh, "cat /proc/sys/kernel/random/boot_id") == bootID {
		t.Fatal("failed cold boot recovery")
	}
	fresh.Close()
	t.Log("cold boot restored disk and SSH identity with new boot ID")
	manager = controller()
	action(Action{Op: "stop", ID: v.ID})
	wait("stopped")
	stop(manager)
	stop(proc)
	runtime()
	controller()
	if v, ok := status(); !ok || v.Phase != "stopped" {
		t.Fatal("stopped guest came back")
	}
	t.Log("stopped guest stayed stopped")
}
