package manager

import (
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestServerDiagnostics(t *testing.T) {
	s := testManager(t)
	s.Accounts = append(s.Accounts, Account{ID: "staff", Role: "admin"}, Account{ID: "member"})
	s.live.lastHeartbeat = time.Now()
	for _, id := range []string{liveOwner, "staff", "member"} {
		encoded, err := json.Marshal(s.view(id))
		if err != nil {
			t.Fatal(err)
		}
		var state struct {
			Diagnostics *serverDiagnostics `json:"diagnostics"`
		}
		if err := json.Unmarshal(encoded, &state); err != nil {
			t.Fatal(err)
		}
		d := state.Diagnostics
		if id == "member" {
			if d != nil {
				t.Fatal("server diagnostics exposed to member")
			}
			continue
		}
		if d == nil || d.Controller.Version == "" || d.Storage != s.live.dir || !d.RuntimeHealthy || d.Runtime != nil {
			t.Fatalf("bad snapshot for %s: %+v", id, d)
		}
	}
	s.Reserve.Disk = 6
	s.live.transfers = 2 << 30
	s.VMs = []VM{{ID: "vm-new", Resources: Resources{Disk: 4}, Runtime: Runtime{Phase: "starting", DiskPolicy: "guaranteed"}}}
	s.live.Plans["vm-new"] = &plan{}
	d := s.diagnostics(s.live.lastHeartbeat.Add(16*time.Second), s.diskSpace(20<<30, nil, ""))
	if d.RuntimeHealthy || *d.WorkingBytes != 8<<30 || d.PendingBytes != 6<<30 {
		t.Fatalf("stale runtime or bad working space: %+v", d)
	}
	d = s.diagnostics(time.Now(), s.diskSpace(7<<30, nil, ""))
	if *d.WorkingBytes != 0 || d.PendingBytes != 6<<30 {
		t.Fatal("overcommitted disk")
	}
	if s.diagnostics(time.Now(), s.diskSpace(0, errors.New("filesystem unavailable"), "")).WorkingBytes != nil {
		t.Fatal("invented free space")
	}
}
