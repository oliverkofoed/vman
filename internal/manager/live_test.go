package manager

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"vman/internal/identity"
)

const testOwner = "admin@example.com"

func dashboard(t *testing.T, s *Manager, email string, q Action, code int) []byte {
	t.Helper()
	b, _ := json.Marshal(q)
	r := httptest.NewRequest("POST", "/v1/action", bytes.NewReader(b))
	r.Header.Set("X-VMAN", "1")
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.liveAPI(w, r, func(*http.Request) string { return email })
	if w.Code != code {
		t.Fatalf("%s: expected %d got %d %s", q.Op, code, w.Code, w.Body)
	}
	return w.Body.Bytes()
}

func tokenCall(t *testing.T, s *Manager, key, method, url string, q Action, retry string, code int) VM {
	t.Helper()
	b, _ := json.Marshal(q)
	r := httptest.NewRequest(method, url, bytes.NewReader(b))
	r.Header.Set("Authorization", "Bearer "+key)
	r.Header.Set("Idempotency-Key", retry)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != code {
		t.Fatalf("%s %s expected %d got %d %s", method, url, code, w.Code, w.Body)
	}
	var v VM
	json.Unmarshal(w.Body.Bytes(), &v)
	return v
}

func TestLiveStorage(t *testing.T) {
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	os.Chmod(dir, 0700)
	cap := Resources{16, 16, 128}
	s, e := openStore(dir, testOwner, cap)
	if e != nil {
		t.Fatal(e)
	}
	dashboard(t, s, "stranger", Action{Op: "reset"}, 403)
	dashboard(t, s, testOwner, Action{Op: "reset"}, 422)
	a := Account{Name: "Member", Email: "friend@example.com", Resources: Resources{2, 4, 30}}
	dashboard(t, s, testOwner, Action{Op: "account", Person: a}, 200)
	dashboard(t, s, a.Email, Action{Op: "host", Actor: liveOwner, Name: "fake", Factor: 2}, 422)
	b := dashboard(t, s, a.Email, Action{Op: "open-agent", Actor: owner}, 200)
	var grant struct {
		Secret string
		Grant  Grant
	}
	if json.Unmarshal(b, &grant) != nil || grant.Secret == "" || grant.Grant.Account == liveOwner {
		t.Fatal("actor spoofing")
	}
	view, _ := json.Marshal(s.view(grant.Grant.Account))
	if bytes.Contains(view, []byte(testOwner)) || bytes.Contains(view, []byte(grant.Secret)) {
		t.Fatal("state leaked")
	}
	s.live.close()
	s, e = openStore(dir, testOwner, cap)
	if e != nil {
		t.Fatal(e)
	}
	defer s.live.close()
	if !bytes.Equal(b, dashboard(t, s, a.Email, Action{Op: "open-agent"}, 200)) {
		t.Fatal("grant changed after restart")
	}
	tokenCall(t, s, grant.Secret, "GET", "/v1/vms", Action{}, "", 200)
	dashboard(t, s, a.Email, Action{Op: "revoke-agent", ID: grant.Grant.ID}, 200)
	tokenCall(t, s, grant.Secret, "GET", "/v1/vms", Action{}, "", 401)
	data, _ := os.ReadFile(dir + "/vman.db")
	if bytes.Contains(data, []byte(grant.Secret)) {
		t.Fatal("plaintext token in DB")
	}
}

func agentToken(t *testing.T, s *Manager, login string) (string, Grant) {
	t.Helper()
	var response struct {
		Secret string
		Grant  Grant
	}
	if err := json.Unmarshal(dashboard(t, s, login, Action{Op: "open-agent"}, 200), &response); err != nil || response.Secret == "" {
		t.Fatal("could not open agent token", err)
	}
	return response.Secret, response.Grant
}

func TestAgentSSHProvisioning(t *testing.T) {
	s := testManager(t)
	s.Reserve.Disk = 0
	s.Images = []Image{{ID: "debian-stable", Source: "Catalog", Cached: true}}
	s.live.Assets["debian-stable"] = asset{GuestVersion: 2, Bytes: 4096}
	token, grant := agentToken(t, s, testOwner)
	q := Action{Name: "agent-build", Image: "debian-stable", Resources: Resources{1, 1, 4}, DiskPolicy: "thin"}
	tokenCall(t, s, token, "POST", "/v1/vms", q, "no-key", 422)
	_, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(private)
	if err != nil {
		t.Fatal(err)
	}
	q.SSHPublicKey = strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey())))
	vm := tokenCall(t, s, token, "POST", "/v1/vms", q, "build", 201)
	retry := tokenCall(t, s, token, "POST", "/v1/vms", q, "build", 200)
	if vm.ID != retry.ID || len(s.VMs) != 1 || vm.SSHKeyFingerprint != ssh.FingerprintSHA256(signer.PublicKey()) {
		t.Fatal("expected one VM with the agent's key")
	}
	p := s.live.Plans[vm.ID]
	if len(s.profile(liveOwner).Keys) != 0 || len(p.Keys) != 1 || p.Keys[0] != q.SSHPublicKey ||
		len(p.KeyGrants) != 1 || p.KeyGrants[0].Issuer != grant.ID {
		t.Fatal("expected a VM-specific SSH grant issued by this token")
	}
	dashboard(t, s, testOwner, Action{Op: "revoke-agent", ID: grant.ID}, 200)
	if len(p.Keys) != 0 || len(p.KeyGrants) != 0 {
		t.Fatal("revocation retained the agent's SSH grant")
	}
}

func TestRealFleet(t *testing.T) {
	dir := os.Getenv("VMAN_FLEET_TEST")
	if dir == "" {
		t.Skip("requires disposable Linux KVM directory")
	}
	s, e := openStore(dir, testOwner, Resources{8, 8, 64})
	if e != nil {
		t.Fatal(e)
	}
	defer s.live.close()
	if len(s.VMs) != 0 {
		t.Fatal("expected disposable empty store")
	}
	other := Account{Name: "Member", Email: "member@example.com", Resources: Resources{2, 2, 10}}
	if len(s.Accounts) == 1 {
		dashboard(t, s, testOwner, Action{Op: "account", Person: other}, 200)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	_, private, _ := ed25519.GenerateKey(nil)
	signer, _ := ssh.NewSignerFromKey(private)
	token := func(email string) string {
		var key string
		json.Unmarshal(dashboard(t, s, email, Action{Op: "token", Name: "smoke"}, 200), &key)
		return key
	}
	primary, friend := token(testOwner), token(other.Email)
	agent, _ := agentToken(t, s, other.Email)
	create := func(key, name, image string) VM {
		q := Action{SSHPublicKey: string(ssh.MarshalAuthorizedKey(signer.PublicKey())), Name: name, Resources: Resources{1, 1, 4}, Image: image, TTL: "5m"}
		retry := identity.NewID()
		v := tokenCall(t, s, key, "POST", "/v1/vms", q, retry, 201)
		if tokenCall(t, s, key, "POST", "/v1/vms", q, retry, 200).ID != v.ID {
			t.Fatal("duplicate id")
		}
		return v
	}
	a := create(primary, "alpha", "debian-stable")
	b := create(primary, "beta", "ubuntu-lts")
	c := create(agent, "delta", "debian-stable")
	wait := func(key string, v VM, phase string) VM {
		for i := 0; i < 60; i++ {
			v = tokenCall(t, s, key, "GET", "/v1/vms/"+v.ID, Action{}, "", 200)
			if v.Phase == phase {
				return v
			}
			if v.Phase == "failed" {
				t.Fatal(v.Problem)
			}
			time.Sleep(time.Second)
		}
		t.Fatalf("%s did not become %s (%s %s)", v.ID, phase, v.Phase, v.Problem)
		return VM{}
	}
	a = wait(primary, a, "running")
	b = wait(primary, b, "running")
	c = wait(agent, c, "running")
	t.Log(a.Name, a.PrivateIP, b.Name, b.PrivateIP, c.Name, c.PrivateIP)
	tokenCall(t, s, friend, "GET", "/v1/vms/"+a.ID, Action{}, "", 404)
	shell := func(v VM, cmd string) string {
		t.Helper()
		s.Lock()
		m := s.live.running[v.ID]
		s.Unlock()
		short, stop := context.WithTimeout(ctx, 5*time.Second)
		defer stop()
		conn, err := m.Dial(short, 22)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(20 * time.Second))
		pub, _, _, _, err := ssh.ParseAuthorizedKey([]byte(v.HostKey))
		if err != nil {
			t.Fatal(err)
		}
		cc, ch, r, err := ssh.NewClientConn(conn, "guest:22", &ssh.ClientConfig{User: "root", Auth: []ssh.AuthMethod{ssh.PublicKeys(signer)}, HostKeyAlgorithms: []string{pub.Type()}, HostKeyCallback: ssh.FixedHostKey(pub)})
		if err != nil {
			t.Fatal(err)
		}
		client := ssh.NewClient(cc, ch, r)
		defer client.Close()
		session, err := client.NewSession()
		if err != nil {
			t.Fatal(err)
		}
		out, err := session.CombinedOutput(cmd)
		if err != nil {
			t.Fatalf("%s: %v %s", cmd, err, out)
		}
		t.Log(string(out))
		return string(out)
	}
	out := shell(a, "echo persistent >/root/check; getent ahostsv4 beta.vman && timeout 4 bash -c 'head -1 < /dev/tcp/beta.vman/22'")
	if !strings.Contains(out, b.PrivateIP) || !strings.Contains(out, "SSH-2.0") {
		t.Fatal("peer unavailable")
	}
	shell(c, fmt.Sprintf("! getent ahostsv4 beta.vman && ! timeout 3 bash -c 'head -1 < /dev/tcp/%s/22'", b.PrivateIP))
	base := "/v1/vms/" + a.ID
	tokenCall(t, s, primary, "POST", base+"/stop", Action{}, "", 200)
	wait(primary, a, "stopped")
	var snap string
	if json.Unmarshal(dashboard(t, s, testOwner, Action{Op: "snapshot", ID: a.ID, Name: "test-snap"}, 200), &snap) != nil {
		t.Fatal("snapshot failed")
	}
	d := create(primary, "copy", snap)
	d = wait(primary, d, "running")
	if d.HostKey == a.HostKey || !strings.Contains(shell(d, "cat /root/check"), "persistent") {
		t.Fatal("clone identity or disk")
	}
	dashboard(t, s, testOwner, Action{Op: "remove-image", ID: snap}, 200)
	tokenCall(t, s, primary, "POST", base+"/start", Action{}, "", 200)
	a2 := wait(primary, a, "running")
	if a.HostKey != a2.HostKey || !strings.Contains(shell(a2, "cat /root/check"), "persistent") {
		t.Fatal("identity or disk lost")
	}
	s.Lock()
	history := s.history(s.VMs)
	s.Unlock()
	if len(history[a.ID]["15"]) == 0 {
		t.Fatal("no samples")
	}
	tokenCall(t, s, primary, "POST", base+"/reboot", Action{}, "", 200)
	a3 := wait(primary, a, "running")
	if a3.HostKey != a.HostKey || !strings.Contains(shell(a3, "cat /root/check"), "persistent") {
		t.Fatal("reboot")
	}
	for _, v := range []VM{a, b, c, d} {
		key := primary
		if v.ID == c.ID {
			key = friend
		}
		tokenCall(t, s, key, "DELETE", "/v1/vms/"+v.ID, Action{}, "", 200)
	}
	for i := 0; i < 40; i++ {
		s.Lock()
		count := len(s.VMs)
		s.Unlock()
		if count == 0 {
			return
		}
		time.Sleep(time.Second)
	}
	t.Fatal("cleanup failed")
}
