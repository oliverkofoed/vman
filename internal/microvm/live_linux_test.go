package microvm

import (
	"context"
	"crypto/ed25519"
	"golang.org/x/crypto/ssh"
	"os"
	"testing"
	"time"
	"vman/internal/seed"
)

func TestKVM(t *testing.T) {
	base := os.Getenv("VMAN_TEST_DIR")
	if base == "" {
		t.Skip("requires disposable VMAN_TEST_DIR")
	}
	_, private, _ := ed25519.GenerateKey(nil)
	signer, _ := ssh.NewSignerFromKey(private)
	m, e := Launch(Boot{Base: base, Disk: base + "/test.ext4", CPU: 1, RAM: 1, UID: 200001, Seed: seed.Config{ID: "vm-test", Name: "smoke", Secret: "test", Keys: []string{string(ssh.MarshalAuthorizedKey(signer.PublicKey()))}}})
	if e != nil {
		t.Fatal(e)
	}
	defer m.Stop()
	for i := 0; i < 60; i++ {
		time.Sleep(time.Second)
		select {
		case <-m.Done():
			t.Fatal("exited")
		default:
		}
		r, e := m.Report()
		if e != nil {
			t.Log(e)
			continue
		}
		t.Log(r)
		if r.HostKey == "" || r.CPU == 0 || r.RAM == 0 || r.Disk == 0 {
			t.Fatal("guest setup incomplete")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		conn, e := m.Dial(ctx, 22)
		if e != nil {
			t.Fatal(e)
		}
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(time.Second * 30))
		key, _, _, _, e := ssh.ParseAuthorizedKey([]byte(r.HostKey))
		if e != nil {
			t.Fatal(e)
		}
		c, ch, req, e := ssh.NewClientConn(conn, "guest:22", &ssh.ClientConfig{User: "root", Auth: []ssh.AuthMethod{ssh.PublicKeys(signer)}, HostKeyAlgorithms: []string{key.Type()}, HostKeyCallback: ssh.FixedHostKey(key)})
		if e != nil {
			t.Fatal(e)
		}
		client := ssh.NewClient(c, ch, req)
		defer client.Close()
		session, e := client.NewSession()
		if e != nil {
			t.Fatal(e)
		}
		out, e := session.CombinedOutput("id; df -h /; systemctl is-active tailscaled; curl --max-time 10 -fsS https://example.com/ -o /dev/null && echo internet-ok")
		t.Log(string(out))
		if e != nil {
			t.Fatal(e)
		}
		return
	}
	t.Fatal("no guest report")
}
