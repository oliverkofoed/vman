package manager

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"golang.org/x/crypto/ssh"
)

func exerciseGuest(t *testing.T, dir, sock string, api http.Client, img string, signer ssh.Signer, action func(Action), wait func(string) VM, status func() (VM, bool), down, up func()) {
	key := string(ssh.MarshalAuthorizedKey(signer.PublicKey()))
	action(Action{Op: "key", Name: "disposable", SSHPublicKey: key})
	action(Action{Op: "create", Name: "feature-test", Image: img, Resources: Resources{1, 1, 4}, UserData: "#!/bin/sh\nset -e\napt-get -o Acquire::Retries=1 -y install ed\necho original >> /opt/runs\n", Restart: "on-failure", TTL: "15m"})
	v := wait("running")
	run := func(v VM, cmd string) string {
		req, _ := http.NewRequest("POST", "http://127.0.0.1:8443/v1/terminal-ticket", strings.NewReader(fmt.Sprintf(`{"id":%q}`, v.ID)))
		req.Header.Set("X-VMAN", "1")
		req.Header.Set("Content-Type", "application/json")
		res, e := api.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer res.Body.Close()
		var ticket string
		if json.NewDecoder(res.Body).Decode(&ticket) != nil || ticket == "" {
			t.Fatal("ticket", res.StatusCode, v)
		}
		d := websocket.Dialer{NetDialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", sock)
		}}
		ws, _, e := d.Dial("ws://127.0.0.1:8443/v1/terminal", http.Header{"Origin": {"http://127.0.0.1:8443"}})
		if e != nil {
			t.Fatal(e)
		}
		defer ws.Close()
		ws.SetReadDeadline(time.Now().Add(10 * time.Second))
		ws.WriteJSON(map[string]string{"ticket": ticket})
		ws.WriteMessage(websocket.TextMessage, []byte("35 100"))
		ws.WriteMessage(websocket.BinaryMessage, []byte("echo BEGIN-$((11+11)); "+cmd+"; echo END-$((11+11))\n"))
		out := ""
		for !strings.Contains(out, "END-22") {
			_, b, e := ws.ReadMessage()
			if e != nil {
				t.Fatal("guest shell", e, out)
			}
			out += string(b)
		}
		_, out, _ = strings.Cut(out, "BEGIN-22")
		out, _, _ = strings.Cut(out, "END-22")
		return strings.TrimSpace(strings.ReplaceAll(out, "\r", ""))
	}
	ready := func() VM {
		for i := 0; i < 60; i++ {
			v, ok := status()
			if ok && v.Phase == "running" && v.Init == "failed" {
				t.Fatal("init failed", run(v, "cloud-init status --long; tail -15 /var/log/cloud-init-output.log; tail -10 /var/log/cloud-init.log"))
			}
			if ok && v.Phase == "running" && v.Init == "ready" && v.KeyStatus == "applied" {
				return v
			}
			time.Sleep(time.Second)
		}
		t.Fatal("provision timeout")
		return VM{}
	}
	v = ready()
	check := func(cmd, want string) {
		t.Helper()
		if got := run(v, cmd); got != want {
			t.Fatalf("%s: got %q want %q", cmd, got, want)
		}
	}
	check("command -v ed", "/usr/bin/ed")
	check("systemctl is-active ssh", "active")
	check("cat /opt/runs", "original")
	machine := run(v, "cat /etc/machine-id")
	hostKey := v.HostKey
	t.Log(img, "provision and terminal passed", v.ID)
	action(Action{Op: "stop", ID: v.ID})
	wait("stopped")
	action(Action{Op: "resize", ID: v.ID, Resources: Resources{2, 2, 5}})
	wait("stopped")
	action(Action{Op: "start", ID: v.ID})
	v = ready()
	check("cat /opt/runs", "original")
	check("nproc", "2")
	check("cat /etc/machine-id", machine)
	check("test $(df -B1 --output=size / | tail -1) -gt 4294967296 && echo grown", "grown")
	if hostKey != v.HostKey {
		t.Fatal("SSH host key changed")
	}
	action(Action{Op: "stop", ID: v.ID})
	wait("stopped")
	src := v.ID
	action(Action{Op: "clone", ID: src, Name: "clone", DiskPolicy: "thin", UserData: "#cloud-config\nruncmd:\n  - echo clone >> /opt/runs\n", Restart: "on-failure"})
	v = ready()
	check("cat /opt/runs", "original\nclone")
	if machine == run(v, "cat /etc/machine-id") || hostKey == v.HostKey {
		t.Fatal("clone identity reused")
	}
	t.Log("resize and clone passed", v.CopyMethod)
	action(Action{Op: "delete", ID: src})
	down()
	connect := func() (*ssh.Client, error) {
		rc := runtimeClient{path: dir + "/runtime.sock"}
		res, _, e := rc.call(context.Background(), runtimeRequest{Op: "attach-v1"})
		if e != nil {
			t.Fatal(e)
		}
		rc.session = res.Session
		c, e := rc.guest(v.ID).Dial(context.Background(), 22)
		if e != nil {
			t.Fatal(e)
		}
		c.SetDeadline(time.Now().Add(time.Minute))
		pub, _, _, _, e := ssh.ParseAuthorizedKey([]byte(v.HostKey))
		if e != nil {
			t.Fatal(e)
		}
		conn, ch, req, e := ssh.NewClientConn(c, "guest:22", &ssh.ClientConfig{User: "root", HostKeyAlgorithms: []string{pub.Type()}, HostKeyCallback: ssh.FixedHostKey(pub), Auth: []ssh.AuthMethod{ssh.PublicKeys(signer)}})
		if e != nil {
			c.Close()
			return nil, e
		}
		return ssh.NewClient(conn, ch, req), nil
	}
	client, e := connect()
	if e != nil {
		t.Fatal(e)
	}
	defer client.Close()
	session, e := client.NewSession()
	if e != nil {
		t.Fatal(e)
	}
	if e = session.Start("exec sleep 180"); e != nil {
		t.Fatal(e)
	}
	ended := make(chan error, 1)
	go func() { ended <- session.Wait() }()
	up()
	action(Action{Op: "remove-key", Name: "disposable"})
	v = ready()
	check("test ! -s /etc/ssh/vman_keys && echo empty", "empty")
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("withdrawn managed SSH session still active")
	}
	if more, e := client.NewSession(); e == nil {
		more.Close()
		t.Fatal("revoked SSH transport opened a new channel")
	}
	down()
	if c, e := connect(); e == nil {
		c.Close()
		t.Fatal("withdrawn key accepted")
	}
	up()
	check("systemctl stop ssh.socket ssh.service tailscaled.service 2>/dev/null; echo alive", "alive")
	check("echo still-here", "still-here")
	down()
	rc := runtimeClient{path: dir + "/runtime.sock"}
	list, _, e := rc.call(context.Background(), runtimeRequest{Op: "attach-v1"})
	if e != nil || len(list.Running) != 1 {
		t.Fatal("expected one running clone", e)
	}
	rc.session = list.Session
	c, secret, e := service(rc.guest(v.ID))
	if e != nil {
		t.Fatal(e)
	}
	fmt.Fprintf(c, "POST /stop HTTP/1.1\r\nHost: guest\r\nConnection: close\r\nContent-Length: 0\r\nAuthorization: Bearer %s\r\n\r\n", secret)
	c.SetReadDeadline(time.Now().Add(4 * time.Second))
	c.Read(make([]byte, 1024))
	c.Close()
	for i := 0; i < 20; i++ {
		res, _, _ := rc.call(context.Background(), runtimeRequest{Op: "attach-v1"})
		if slices.Contains(res.Exits, v.ID) {
			break
		}
		time.Sleep(time.Second)
	}
	up()
	v = ready()
	if v.Attempts != 1 {
		t.Fatal("no recovery", v)
	}
	check("cat /opt/runs", "original\nclone")
	check("test ! -s /etc/ssh/vman_keys && echo empty", "empty")
	action(Action{Op: "delete", ID: v.ID})
	for i := 0; i < 20; i++ {
		if m, ok := status(); ok && m.ID == "" {
			break
		}
		time.Sleep(time.Second)
	}
	req, _ := http.NewRequest("GET", "http://127.0.0.1:8443/v1/history?step=15", nil)
	req.Header.Set("X-VMAN", "1")
	res, e := api.Do(req)
	if e != nil {
		t.Fatal(e)
	}
	defer res.Body.Close()
	var h struct {
		Archive []Archived
		History map[string]any
	}
	if json.NewDecoder(res.Body).Decode(&h) != nil || len(h.Archive) != 2 || len(h.History) != 2 {
		t.Fatal("missing history", h)
	}
	if disks, e := os.ReadDir(dir + "/disks"); e != nil || len(disks) > 0 {
		t.Fatal("disk leak")
	}
	t.Log("key withdrawal, recovery during controller outage and archive passed")
	action(Action{Op: "create", Name: "failure", SSHPublicKey: key, Image: img, DiskPolicy: "thin", Resources: Resources{1, 1, 4}, UserData: "#!/bin/sh\necho once >> /opt/runs\nexit 1\n", TTL: "5m"})
	for attempt := 0; attempt < 2; attempt++ {
		v = wait("running")
		for i := 0; i < 30 && v.Init != "failed"; i++ {
			time.Sleep(time.Second)
			v, _ = status()
		}
		if v.Init != "failed" {
			t.Fatal("failing user data reported", v.Init)
		}
		check("cat /opt/runs", "once")
		if attempt == 0 {
			action(Action{Op: "stop", ID: v.ID})
			wait("stopped")
			action(Action{Op: "start", ID: v.ID})
		}
	}
	t.Log("failed script did not replay")
}
