package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestDiskPressureBoundaries(t *testing.T) {
	for _, tt := range []struct {
		free int64
		want string
	}{
		{10 << 30, "normal"}, {10<<30 - 1, "warning"}, {4<<30 + 1, "warning"}, {4 << 30, "critical"}, {-1, "critical"},
	} {
		if got := defaultDiskLimits.pressure(tt.free, nil); got != tt.want {
			t.Errorf("%d: got %s, want %s", tt.free, got, tt.want)
		}
	}
	if defaultDiskLimits.pressure(0, errors.New("statfs")) != "unknown" {
		t.Fatal("missing filesystem reported as full")
	}
}

func TestDiskPressureConfig(t *testing.T) {
	s := testManager(t)
	member := Account{Name: "Member", Email: "member@example.com", Resources: Resources{2, 2, 10}}
	dashboard(t, s, testOwner, Action{Op: "account", Person: member}, 200)
	q := Action{Op: "host", Name: s.Host, Factor: s.Factor, Resources: s.Reserve}
	for _, limits := range []DiskLimits{{0, 0}, {4, 4}, {3, 4}, {8, -1}, {1 << 30, 5}} {
		q.DiskLimits = &limits
		dashboard(t, s, testOwner, q, 422)
	}
	limits := DiskLimits{20, 9}
	q.DiskLimits = &limits
	dashboard(t, s, member.Email, q, 422)
	if s.DiskLimits != defaultDiskLimits {
		t.Fatal("limits changed without authorization")
	}
	dashboard(t, s, testOwner, q, 200)
	q.DiskLimits = nil
	dashboard(t, s, testOwner, q, 200)
	saved, err := s.encode()
	if err != nil {
		t.Fatal(err)
	}
	s.DiskLimits = DiskLimits{}
	if err = s.restore(saved); err != nil || s.DiskLimits != limits {
		t.Fatal("lost custom limits", err)
	}
	var old map[string]json.RawMessage
	if err = json.Unmarshal(saved, &old); err != nil {
		t.Fatal(err)
	}
	var state map[string]json.RawMessage
	if err = json.Unmarshal(old["State"], &state); err != nil {
		t.Fatal(err)
	}
	delete(state, "diskLimits")
	old["State"], _ = json.Marshal(state)
	saved, _ = json.Marshal(old)
	if err = s.restore(saved); err != nil || s.DiskLimits != defaultDiskLimits {
		t.Fatal("old stores require defaults", err)
	}
}

func TestPendingDiskCosts(t *testing.T) {
	s := testManager(t)
	s.live.Assets["base"] = asset{URL: "base.gz", Bytes: 1 << 30}
	for _, id := range []string{"a", "b"} {
		s.VMs = append(s.VMs, VM{ID: id, Image: "base", Runtime: Runtime{Phase: "starting", DiskPolicy: "thin"}, Resources: Resources{Disk: 12}})
		s.live.Plans[id] = &plan{}
	}
	if s.pendingBytes("") != 3<<30 || s.pendingBytes("base") != 2<<30 {
		t.Fatal("missing catalog must be reserved exactly once")
	}
	s.live.downloads["base"] = make(chan struct{})
	s.live.transfers = 1 << 30
	if s.pendingBytes("") != 3<<30 {
		t.Fatal("in-flight catalog counted twice")
	}
	s.live.Plans["b"].Source = "src"
	if s.pendingBytes("") != 14<<30 {
		t.Fatal("thin clone must allow full copy")
	}
	s.live.Plans["a"].SizeChange = &diskChange{}
	if s.pendingBytes("") != 25<<30 {
		t.Fatal("resize must allow full replacement")
	}
}

func TestDiskPressureRequests(t *testing.T) {
	s := testManager(t)
	s.Reserve.Disk = 0
	s.Images = []Image{{ID: "base", Source: "Catalog", Name: "Base"}}
	sha := strings.Repeat("0", 64)
	s.live.Assets["base"] = asset{ID: "base", URL: "base.gz", Bytes: 1 << 30, SHA256: sha}
	stopped := VM{ID: "idle", Name: "idle", Image: "base", Account: liveOwner, Resources: Resources{1, 1, 4}, Runtime: Runtime{Phase: "stopped", GuestVersion: 2, CPUMode: sharedCPU}}
	running := stopped
	running.ID, running.Name, running.Started, running.Phase = "busy", "busy", 1, "running"
	s.VMs = []VM{stopped, running}
	for _, v := range s.VMs {
		s.live.Plans[v.ID] = &plan{Provisioned: true}
	}
	var token string
	if err := json.Unmarshal(dashboard(t, s, testOwner, Action{Op: "token", Name: "pressure"}, 200), &token); err != nil {
		t.Fatal(err)
	}
	// Reserve all remaining space without writing bytes to the filesystem.
	s.live.transfers = 1 << 60
	create := Action{Op: "create", Name: "new", Image: "base", Resources: Resources{1, 1, 4}}
	for _, q := range []Action{
		create,
		{Op: "clone", ID: "idle", Name: "copy"},
		{Op: "snapshot", ID: "idle", Name: "backup"},
		{Op: "resize", ID: "idle", Resources: Resources{Disk: 5}},
		{Op: "resize", ID: "idle", DiskPolicy: "guaranteed"},
		{Op: "cache", ID: "base"},
		{Op: "import", SHA: sha, URL: "https://example.invalid/fs"},
	} {
		if b := dashboard(t, s, testOwner, q, 422); !strings.Contains(string(b), "critical disk pressure") {
			t.Fatalf("%s: %s", q.Op, b)
		}
	}
	r := httptest.NewRequest("POST", "/v1/upload", strings.NewReader("data"))
	r.Header.Set("X-VMAN", "1")
	w := httptest.NewRecorder()
	s.liveAPI(w, r, func(*http.Request) string { return testOwner })
	if w.Code != 422 || !strings.Contains(w.Body.String(), "critical disk pressure") {
		t.Fatal(w.Code, w.Body.String())
	}
	tokenCall(t, s, token, "POST", "/v1/vms", create, "retry", 422)
	if len(s.VMs) != 2 || s.find("busy").Phase != "running" || s.find("idle").Disk != 4 {
		t.Fatal("pressure changed existing VMs")
	}
	// A restarted controller can discover less disk than the existing quotas.
	s.live.capacity.Disk = 2
	if s.capacity(s.Accounts, s.VMs, s.Reserve, s.Factor) == nil {
		t.Fatal("expected saved allocations to exceed current disk capacity")
	}
	dashboard(t, s, testOwner, Action{Op: "resize", ID: "idle", Resources: Resources{CPU: 2}}, 200)
	dashboard(t, s, testOwner, Action{Op: "start", ID: "idle"}, 200)
	dashboard(t, s, testOwner, Action{Op: "stop", ID: "busy"}, 200)
	dashboard(t, s, testOwner, Action{Op: "delete", ID: "busy"}, 200)
	s.live.transfers = 0
	if s.find("idle").Phase != "starting" || s.find("busy").Phase != "deleting" {
		t.Fatal("recovery operations blocked")
	}
	if _, err := os.Stat(s.imagePath("base")); !os.IsNotExist(err) {
		t.Fatal("unexpected cache write")
	}
	available, err := s.allocatableSpace("")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.checkSpace(available+(1<<30), ""); err == nil || !strings.Contains(err.Error(), "safety margin") {
		t.Fatal("allowed spending safety margin", err)
	}
	if err = s.checkSpace(1024, ""); err != nil {
		t.Fatal("did not recover after pressure cleared", err)
	}
}

func TestDiskWriterPreservesHeadroom(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "stage")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	w := diskWriter{file: f, headroom: 1 << 60}
	if n, err := w.Write([]byte("data")); n != 0 || !errors.Is(err, errDiskPressure) {
		t.Fatalf("wrote %d bytes: %v", n, err)
	}
	w.headroom = 0
	if n, err := w.Write([]byte("data")); n != 4 || err != nil {
		t.Fatalf("wrote %d bytes: %v", n, err)
	}
}
