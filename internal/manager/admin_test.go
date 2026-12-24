package manager

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestServerAdmin(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	open := func() *Manager {
		s, e := openStore(dir, testOwner, Resources{16, 32, 120})
		if e != nil {
			t.Fatal(e)
		}
		return s
	}
	s := open()
	friend := Account{Name: "Friend", Email: "friend@example.com", Resources: Resources{2, 4, 10}}
	save := func(email string, a Account, code int) {
		dashboard(t, s, email, Action{Op: "account", Person: a, Actor: liveOwner}, code)
	}
	save(testOwner, friend, 200)
	friend = s.Accounts[1]
	friend.Role = "admin"
	save(friend.Email, friend, 422)
	friend.Role = "owner"
	save(testOwner, friend, 422)
	friend.Role = "admin"
	save(testOwner, friend, 200)
	friend.Role = ""
	friend.Disk = 11
	save(testOwner, friend, 200) // older clients can edit quotas without changing a role
	s.live.close()
	s = open()
	defer s.live.close()
	if !s.isAdmin(liveOwner) || !s.isAdmin(friend.ID) {
		t.Fatal("role missing after restart")
	}
	host := Action{Op: "host", Name: "shared-host", Resources: s.Reserve, Factor: 1}
	dashboard(t, s, friend.Email, host, 200)
	member := Account{Name: "Member", Email: "member@example.com", Resources: Resources{1, 1, 6}}
	save(friend.Email, member, 200)
	member = s.Accounts[2]
	yes := true
	for _, id := range []string{friend.ID, liveOwner} {
		dashboard(t, s, friend.Email, Action{Op: "suspend", ID: id, Enabled: &yes}, 422)
	}
	for _, a := range []Account{s.Accounts[0], friend} {
		a.Role = "member"
		save(friend.Email, a, 422)
	}
	dashboard(t, s, friend.Email, Action{Op: "suspend", ID: member.ID, Enabled: &yes}, 200)
	dashboard(t, s, testOwner, Action{Op: "open-agent"}, 200)
	s.VMs = []VM{{ID: "vm-first", Account: liveOwner, Name: "first"}}
	s.Archive = []Archived{{ID: "vm-archived", Account: liveOwner, Deleted: time.Now().Unix()}}
	checkView := func(admin bool) {
		t.Helper()
		var view struct {
			State
			Admin bool
		}
		b, e := json.Marshal(s.view(friend.ID))
		if e != nil || json.Unmarshal(b, &view) != nil {
			t.Fatal("view")
		}
		if view.Admin != admin || (view.Startup != nil) != admin || (len(view.VMs) == 1) != admin || (len(view.Accounts) == 3) != admin || len(view.Agents) != 0 {
			t.Fatalf("incorrect access for admin=%v", admin)
		}
		h, e := s.archived(friend.ID, url.Values{"step": {"15"}})
		if e != nil {
			t.Fatal(e)
		}
		b, _ = json.Marshal(h)
		if strings.Contains(string(b), "vm-archived") != admin {
			t.Fatal("archive visibility")
		}
	}
	checkView(true)
	friend.Role = "member"
	save(testOwner, friend, 200)
	dashboard(t, s, friend.Email, host, 422)
	checkView(false)
	member.Role = "admin"
	member.ID = ""
	member.Email = "new@example.com"
	save(testOwner, member, 200)
	if !s.isAdmin(s.Accounts[3].ID) {
		t.Fatal("add account with admin role")
	}
}
