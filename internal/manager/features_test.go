package manager

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"vman/internal/identity"
	"vman/internal/metrics"
	"vman/internal/seed"
)

func TestDeletedHistory(t *testing.T) {
	s := testManager(t)
	v := VM{ID: "vm-arch", Name: "same", Account: "other", Resources: Resources{2, 2, 4}, Created: time.Now().Unix() - 1000}
	s.live.Plans[v.ID] = &plan{UserData: "private script"}
	s.VMs = []VM{v}
	s.trackSize(v)
	s.measure(v, seed.Report{RAM: 1 << 30, Disk: 2 << 30})
	v.RAM = 4
	s.removeVM(v, "Expired")
	if len(s.VMs) != 0 {
		t.Fatal("expired VM still live")
	}
	s.checkpoint()
	data, e := s.encode()
	if e != nil {
		t.Fatal(e)
	}
	s.Archive = nil
	if e = s.restore(data); e != nil {
		t.Fatal(e)
	}
	get := func(actor string) string {
		result, e := s.archived(actor, url.Values{"step": {"15"}})
		if e != nil {
			t.Fatal(e)
		}
		b, _ := json.Marshal(result)
		return string(b)
	}
	if strings.Contains(get("another"), v.ID) || strings.Contains(get("other"), "private script") || !strings.Contains(get(liveOwner), "Expired") {
		t.Fatal("archive visibility")
	}
	if len(s.Archive[0].Allocations) != 2 || s.history([]VM{v})[v.ID]["15"][0][9] != 1 {
		t.Fatal("historical allocation changed")
	}
	s.purgeArchive(time.Now().Unix() + metrics.Retention + 1)
	if len(s.Archive) != 0 {
		t.Fatal("expired history retained")
	}
}

func TestRecoveryLimitAndCancellation(t *testing.T) {
	s := testManager(t)
	s.VMs = []VM{{ID: "vm-retry", Account: liveOwner, Started: 123, Runtime: Runtime{Restart: "on-failure", Phase: "running"}}}
	s.live.Plans["vm-retry"] = &plan{Provisioned: true}
	for i, delay := range []int64{5, 15, 30, 60, 120} {
		v := &s.VMs[0]
		s.guestExit(v, 1000)
		if v.Phase != "backoff" || v.Started == 0 || v.RetryAt != 1000+delay || v.Attempts != i+1 {
			t.Fatal(v)
		}
		b, _ := s.encode()
		if e := s.restore(b); e != nil {
			t.Fatal(e)
		}
	}
	s.guestExit(&s.VMs[0], 1000)
	if s.VMs[0].Started != 0 || s.VMs[0].Phase != "failed" {
		t.Fatal("loop not stopped")
	}
	v := &s.VMs[0]
	v.Started = 2000
	v.Attempts = 0
	s.guestExit(v, 2000)
	if _, e := s.changePower(0, "stop"); e != nil {
		t.Fatal(e)
	}
	s.step(v.ID)
	if v.Phase != "stopped" || v.RetryAt != 0 {
		t.Fatal(v)
	}
}

func TestManagedAccess(t *testing.T) {
	s := testManager(t)
	s.Accounts = append(s.Accounts, Account{ID: "member", Email: "member@example.org"})
	v := VM{ID: "vm-access", Account: "member", Runtime: Runtime{GuestVersion: 2, Phase: "running", KeyStatus: "applied"}}
	s.VMs = []VM{v}
	p := &plan{KeyGrants: []keyGrant{{Key: "a", Name: "desktop"}, {Key: "a", Issuer: "agent"}, {Key: "b", Name: "other"}}}
	s.live.Plans[v.ID] = p
	token := s.issue("agent", v.Account, &Grant{Expires: time.Now().Unix() + 60})
	s.reconcileKeys(v, p)
	s.withdrawKey(v.Account, "desktop", "a")
	if len(p.Keys) != 2 {
		t.Fatal("duplicate key withdrawn too early")
	}
	s.credentials[identity.Digest(token)].grant.Expires = 1
	s.reconcileKeys(v, p)
	if strings.Join(p.Keys, "") != "b" || s.VMs[0].KeyStatus != "pending" {
		t.Fatal("expired grant retained")
	}
	enabled := true
	q := Action{Actor: liveOwner, Op: "suspend", ID: v.Account, Enabled: &enabled}
	if _, e := s.apply(q); e != nil || len(p.Keys) != 0 || len(s.credentials) > 0 {
		t.Fatal("suspension failed", e)
	}
	enabled = false
	if _, e := s.apply(q); e != nil || strings.Join(p.Keys, "") != "b" {
		t.Fatal(e, p.Keys)
	}
	for _, a := range s.Accounts {
		r := httptest.NewRequest("POST", "/v1/terminal-ticket", strings.NewReader(`{"id":"vm-access"}`))
		r.Header.Set("X-VMAN", "1")
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		s.liveAPI(w, r, func(*http.Request) string { return a.Email })
		if (w.Code == 200) != (a.ID == v.Account) {
			t.Fatal(a.ID, w.Code)
		}
	}
}

func TestDiskCommitRecovery(t *testing.T) {
	s := testManager(t)
	v := VM{ID: "vm-disk", Account: liveOwner, Runtime: Runtime{CPUMode: sharedCPU, Phase: "stopped", DiskPolicy: "thin"}, Resources: Resources{1, 1, 4}}
	s.VMs = []VM{v}
	s.live.Plans[v.ID] = &plan{Provisioned: true}
	path := s.disk(v.ID)
	if e := os.WriteFile(path, []byte("original"), 0600); e != nil {
		t.Fatal(e)
	}
	if e := os.Truncate(path, 4<<30); e != nil {
		t.Fatal(e)
	}
	q := Action{Actor: liveOwner, Op: "resize", ID: v.ID, Resources: Resources{2, 2, 3}}
	if _, e := s.apply(q); e == nil {
		t.Fatal("shrink accepted")
	}
	s.Reserve.Disk = 0
	q.Disk = 5
	if _, e := s.apply(q); e != nil {
		t.Fatal(e)
	}
	if _, e := s.changePower(0, "start"); e == nil {
		t.Fatal("started during resize")
	}
	if e := os.WriteFile(path+".new", []byte("new"), 0600); e != nil {
		t.Fatal(e)
	}
	if e := os.Truncate(path+".new", 5<<30); e != nil {
		t.Fatal(e)
	}
	if e := os.Rename(path+".new", path); e != nil {
		t.Fatal(e)
	}
	original, _ := os.Stat(path)
	s.step(v.ID)
	after, _ := os.Stat(path)
	if !os.SameFile(original, after) || s.VMs[0].Phase != "stopped" || s.VMs[0].Filesystem != "pending" {
		t.Fatal("committed disk copied twice")
	}
}

func TestScopedOperations(t *testing.T) {
	s := &Manager{}
	s.reset()
	res, e := s.apply(Action{Actor: "alex", Op: "agent", Grant: Grant{Name: "CI", Lifetime: 2, Count: 2, Power: true, Resources: Resources{2, 4, 30}}})
	if e != nil {
		t.Fatal(e)
	}
	key := res.(map[string]any)["secret"].(string)
	post := func(path, payload string, want int) VM {
		t.Helper()
		r := httptest.NewRequest("POST", "/v1/vms"+path, strings.NewReader(payload))
		r.Header.Set("Authorization", "Bearer "+key)
		r.Header.Set("Idempotency-Key", "repeat")
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatal(path, w.Code, w.Body.String())
		}
		var v VM
		json.Unmarshal(w.Body.Bytes(), &v)
		return v
	}
	v := post("", `{"name":"base","image":"debian-stable","vcpus":1,"ramGiB":1,"diskGiB":4}`, 201)
	path := "/" + v.ID + "/"
	post(path+"stop", "", 200)
	post(path+"resize", `{"vcpus":2}`, 403)
	post(path+"clone", `{"name":"copy"}`, 403)
	g := s.credentials[identity.Digest(key)].grant
	g.Resize = true
	g.Clone = true
	post(path+"resize", `{"vcpus":3}`, 403)
	post(path+"resize", `{"vcpus":1}`, 200)
	clone := post(path+"clone", `{"name":"copy"}`, 201)
	if clone.ID == v.ID || post(path+"clone", `{"name":"copy"}`, 200).ID != clone.ID {
		t.Fatal("duplicate clone")
	}
}

// Use a private, disposable copy of a pre-upgrade inventory. This test never
// attaches to a runtime or contacts providers.
func TestUpgradeCopy(t *testing.T) {
	dir := os.Getenv("VMAN_MIGRATION_COPY")
	if dir == "" {
		t.Skip("requires disposable VMAN_MIGRATION_COPY")
	}
	s, e := openStore(dir, "", Resources{64, 512, 8192})
	if e != nil {
		t.Fatal(e)
	}
	accounts, guests := len(s.Accounts), len(s.VMs)
	s.live.close()
	s, e = openStore(dir, "", Resources{64, 512, 8192})
	if e != nil {
		t.Fatal(e)
	}
	defer s.live.close()
	var version int
	if e = s.live.db.QueryRow("PRAGMA user_version").Scan(&version); e != nil || version != 1 || accounts != len(s.Accounts) || guests != len(s.VMs) {
		t.Fatal("inventory migration failed")
	}
}
