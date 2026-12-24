package manager

import (
	"crypto/ed25519"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"vman/internal/identity"
)

func TestAgentScope(t *testing.T) {
	s := &Manager{}
	s.reset()
	res, err := s.apply(Action{Actor: "alex", Op: "agent", Grant: Grant{Name: "CI", Lifetime: 2, Count: 1, Power: true, Resources: Resources{2, 4, 30}}})
	if err != nil {
		t.Fatal(err)
	}
	secret := res.(map[string]any)["secret"].(string)
	do := func(method, path, body, key string, want int) string {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+secret)
		r.Header.Set("Idempotency-Key", key)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: %d != %d, %s", method, path, w.Code, want, w.Body)
		}
		return w.Body.String()
	}
	const base = "/v1/vms"
	const spec = `{"actor":"oliver","op":"reset","image":"debian-stable","name":"runner","vcpus":2,"ramGiB":4,"diskGiB":30}`
	do("GET", "/v1/state", "", "", 403)
	do("GET", base+"/vm-16", "", "", 404)
	do("POST", base, strings.Replace(spec, "30", "50", 1), "", 403)
	do("POST", base, strings.Replace(spec, "}", `,"ttl":"8h"}`, 1), "", 403)
	do("POST", base, strings.Replace(spec, "debian-stable", "devbox", 1), "", 403)
	body := do("POST", base, spec, "retry", 201)
	var v VM
	if err := json.Unmarshal([]byte(body), &v); err != nil || v.Account != "alex" || v.Expires-v.Created != 7200 {
		t.Fatal(body)
	}
	if do("POST", base, spec, "retry", 200) != body {
		t.Fatal("Idempotency")
	}
	do("POST", base, spec, "new", 403)
	do("POST", base+"/"+v.ID+"/stop", "", "", 200)
	do("DELETE", base+"/"+v.ID, "", "", 403)
	do("POST", base, spec, "again", 403)
	do("POST", base+"/"+v.ID+"/start", "", "", 200)
	a := s.credentials[identity.Digest(secret)]
	a.grant.Expires = time.Now().Unix() - 10
	do("GET", base, "", "", 401)
	a.grant.Expires = time.Now().Unix() + 100
	do("GET", base, "", "", 200)
	s.apply(Action{Op: "revoke-agent", Actor: "alex", ID: a.id})
	do("GET", base, "", "", 401)
}

func TestQuotasAndExpiry(t *testing.T) {
	s := &Manager{}
	s.reset()
	q := Action{Op: "create", Actor: "alex", Image: "fedora", Name: "temp", Resources: Resources{3, 4, 40}}
	if _, err := s.apply(q); err == nil {
		t.Fatal("reserved limit")
	}
	q.CPU = 2
	if _, err := s.apply(q); err != nil {
		t.Fatal(err)
	}
	if !s.Images[3].Cached {
		t.Fatal("image not cached")
	}
	s.VMs[0].Expires = time.Now().Unix() - 1
	s.VMs[1].Expires = time.Now().Unix() - 1
	s.expire()
	if len(s.Routes[0].Targets) != 1 || len(s.VMs) != 11 {
		t.Fatal("expiry failed")
	}
	for _, v := range s.VMs {
		if v.Name == "temp" {
			t.Fatal("expired VM")
		}
	}
}

func TestAgentTokenHistory(t *testing.T) {
	s := &Manager{}
	s.reset()
	q := Action{Actor: owner, Op: "open-agent"}
	res, err := s.apply(q)
	if err != nil {
		t.Fatal(err)
	}
	grant := s.Agents[0]
	if grant.Expires != time.Unix(grant.Created, 0).UTC().AddDate(1, 0, 0).Unix() {
		t.Fatal("not one calendar year")
	}
	secret := res.(map[string]any)["secret"].(string)
	next, err := s.apply(q)
	if err != nil || len(s.Agents) != 1 || next.(map[string]any)["secret"] != secret {
		t.Fatal("repeat visit created a duplicate")
	}
	state, err := json.Marshal(s.State)
	if err != nil || strings.Contains(string(state), secret) {
		t.Fatal("unexpected state serialization")
	}
	if _, err := s.apply(Action{Actor: "alex", Op: "open-agent", ID: grant.ID}); err == nil {
		t.Fatal("token from another account")
	}
	if _, err := s.apply(Action{Actor: owner, Op: "revoke-agent", ID: grant.ID}); err != nil {
		t.Fatal(err)
	}
	if res, err := s.apply(q); err != nil || res != nil || len(s.Agents) != 1 || s.Agents[0].Revoked == 0 {
		t.Fatal("revocation must not trigger automatic replacement")
	}
	if _, err := s.apply(Action{Actor: "alex", Op: "open-agent"}); err != nil || len(s.Agents) != 2 {
		t.Fatal("missing second account's grant")
	}
	if _, err := s.apply(Action{Actor: owner, Op: "agent", Name: "CI"}); err != nil {
		t.Fatal(err)
	}
	s.Agents[2].Expires = time.Now().Unix() - 10
	if res, err := s.apply(q); err != nil || res != nil || len(s.Agents) != 3 {
		t.Fatal("expired token reopened or replaced")
	}
}

func TestVMScopedSSHKey(t *testing.T) {
	s := &Manager{}
	s.reset()
	key, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	pub, err := ssh.NewPublicKey(key)
	if err != nil {
		t.Fatal(err)
	}
	line := string(ssh.MarshalAuthorizedKey(pub))
	q := Action{Op: "create", Actor: owner, Name: "demo", Image: "debian-stable", Resources: Resources{1, 2, 10}}
	for _, bad := range []string{"not-a-key", line + line, "no-pty " + line, "-----BEGIN OPENSSH PRIVATE KEY-----"} {
		q.SSHPublicKey = bad
		if _, err := s.apply(q); err == nil {
			t.Fatal("invalid input accepted")
		}
	}
	q.SSHPublicKey = line
	result, err := s.apply(q)
	if err != nil {
		t.Fatal(err)
	}
	vm := result.(VM)
	if vm.SSHKeyFingerprint != ssh.FingerprintSHA256(pub) {
		t.Fatal("unexpected SSH fingerprint")
	}
	state, _ := json.Marshal(s.State)
	if strings.Contains(string(state), strings.TrimSpace(line)) {
		t.Fatal("raw key retained")
	}
	if _, err := s.apply(Action{Op: "stop", ID: vm.ID}); err != nil {
		t.Fatal(err)
	}
	restored, err := s.apply(Action{Op: "start", ID: vm.ID})
	if err != nil || restored.(VM).SSHKeyFingerprint != vm.SSHKeyFingerprint {
		t.Fatal("SSH key lost after restart")
	}
}
