package manager

import (
	"errors"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"vman/internal/microvm"
)

func smtHost() cpuTopology {
	return cpuTopology{
		Allowed: []int{0, 1, 2, 3, 4, 5, 6, 7},
		Cores:   []cpuCore{{0, []int{0, 4}}, {1, []int{1, 5}}, {1, []int{2, 6}}, {1, []int{3, 7}}},
	}
}

func TestCorePlacement(t *testing.T) {
	topo := smtHost()
	ids, cost, e := topo.selectCores(2, map[int]bool{})
	if e != nil || ids != "1,2" || cost != 4 {
		t.Fatalf("expected one NUMA node, got %q (%d): %v", ids, cost, e)
	}
	ids, cost, e = topo.selectCores(2, map[int]bool{1: true, 2: true})
	if e != nil || ids != "0,3" || cost != 4 {
		t.Fatal("failed to span nodes when necessary")
	}
	if _, _, e = topo.selectCores(3, map[int]bool{1: true, 2: true}); e == nil {
		t.Fatal("overlapping cores")
	}
	active := []machineSpec{
		{ID: "ded", Mode: dedicatedCPU, Pins: "1,2", CPU: 2},
		{ID: "shared", Mode: sharedCPU, CPU: 6},
		{ID: "res", Mode: reservedCPU, CPU: 2},
	}
	pools, e := topo.pools(active)
	if e != nil || !slices.Equal(pools.reserved, []int{0, 3}) || !slices.Equal(pools.shared, []int{4, 7}) || !slices.Equal(pools.pins["ded"], []int{1, 2}) {
		t.Fatalf("unexpected masks %+v %v", pools, e)
	}
	for _, pins := range []string{"1", "1,1", "2,1", "1,5", "5,6", "88,89", ""} {
		active[0].Pins = pins
		if _, e = topo.pools(active); e == nil {
			t.Fatalf("accepted pins %q", pins)
		}
	}
	active[0].Pins = "1,2"
	if _, e = topo.pools(append(active, machineSpec{ID: "collision", Mode: dedicatedCPU, Pins: "2", CPU: 1})); e == nil {
		t.Fatal("runtime accepted duplicate core")
	}
}

func TestCPUAccounting(t *testing.T) {
	s := testManager(t)
	s.live.cpus = smtHost()
	s.live.capacity.CPU = 8
	a := s.Accounts[0]
	a.CPU = 30
	reserve := Resources{CPU: 1}
	v := func(mode string, cpu int) VM {
		return VM{ID: mode, Account: a.ID, Name: mode, Started: 1, Resources: Resources{cpu, 1, 4}, Runtime: Runtime{CPUMode: mode}}
	}
	ded := v(dedicatedCPU, 2)
	if err := s.place(&ded); err != nil {
		t.Fatal(err)
	}
	// Two entire SMT cores use four slots. One reserved CPU and one
	// host slot leave two logical CPUs, or six shared vCPUs at factor 3.
	vms := []VM{ded, v(reservedCPU, 1), v(sharedCPU, 6)}
	if e := s.capacity([]Account{a}, vms, reserve, 3); e != nil {
		t.Fatal(e)
	}
	vms[2].CPU++
	if e := s.capacity([]Account{a}, vms, reserve, 3); e == nil {
		t.Fatal("overcommitted dedicated siblings")
	}
	vms[0].releaseCPU()
	if e := s.capacity([]Account{a}, vms, reserve, 3); e != nil {
		t.Fatal(e)
	}
	a.CPU = 5
	a.Reserved[0] = true
	held, shared, e := cpuUsage(a, []VM{ded, v(reservedCPU, 1)})
	if e != nil || held != 7 || shared != 0 {
		t.Fatal("double charged reserved capacity", held, shared, e)
	}
}

func TestCPUAccessAndLifecycle(t *testing.T) {
	s := &Manager{}
	s.reset()
	q := Action{Actor: "alex", Op: "create", Name: "restricted", CPUMode: dedicatedCPU, Image: "debian-stable", Resources: Resources{2, 1, 4}}
	if _, e := s.apply(q); e == nil {
		t.Fatal("dedicated permission bypass")
	}
	q.CPUMode = "automatic"
	if _, e := s.apply(q); e == nil {
		t.Fatal("bad mode")
	}
	q.CPUMode = ""
	res, e := s.apply(q)
	if e != nil || res.(VM).CPUMode != reservedCPU {
		t.Fatal("legacy default", e)
	}
	id := res.(VM).ID
	change := Action{Actor: "alex", Op: "cpu-mode", ID: id, CPUMode: dedicatedCPU}
	if _, e = s.apply(change); e == nil {
		t.Fatal("changed running VM")
	}
	if _, e = s.apply(Action{Actor: "alex", Op: "stop", ID: id}); e != nil {
		t.Fatal(e)
	}
	if _, e = s.apply(change); e == nil {
		t.Fatal("unprivileged mode change")
	}
	user := s.Accounts[1]
	user.MaxCPUMode = dedicatedCPU
	if _, e = s.apply(Action{Op: "account", Person: user, Actor: owner}); e != nil {
		t.Fatal(e)
	}
	if _, e = s.apply(change); e != nil {
		t.Fatal(e)
	}
	if _, e = s.apply(Action{Actor: "alex", Op: "start", ID: id}); e != nil || s.find(id).PinnedCPUs == "" {
		t.Fatal("missing allocation", e)
	}
	user.MaxCPUMode = reservedCPU
	if _, e = s.apply(Action{Op: "account", Person: user, Actor: owner}); e == nil {
		t.Fatal("revoked active CPU mode")
	}
	if _, e = s.apply(Action{Actor: "alex", Op: "stop", ID: id}); e != nil || s.find(id).PinnedCPUs != "" {
		t.Fatal("stop retained cores")
	}
	if _, e = s.apply(Action{Op: "account", Person: user, Actor: owner}); e != nil {
		t.Fatal(e)
	}
	if _, e = s.apply(Action{Actor: "alex", Op: "start", ID: id}); e == nil {
		t.Fatal("start bypassed account permissions")
	}
}

func TestAgentCPUModes(t *testing.T) {
	s := &Manager{}
	s.reset()
	key, e := s.apply(Action{Actor: "alex", Op: "open-agent"})
	if e != nil {
		t.Fatal(e)
	}
	secret := key.(map[string]any)["secret"].(string)
	post := func(mode string, want int) {
		req := httptest.NewRequest("POST", "/v1/vms", strings.NewReader(`{"actor":"oliver","image":"debian-stable","name":"runner","cpuMode":"`+mode+`","vcpus":1,"ramGiB":1,"diskGiB":4}`))
		req.Header.Set("Authorization", "Bearer "+secret)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("unexpected HTTP %d %s", w.Code, w.Body.String())
		}
	}
	post(dedicatedCPU, 422)
	post(reservedCPU, 201)
}

type testMaskGuest struct {
	microvm.Instance
	masks [][]int
}

func (g *testMaskGuest) SetCPUs(ids []int) error {
	g.masks = append(g.masks, slices.Clone(ids))
	return nil
}

func TestAffinityRollback(t *testing.T) {
	g := &testMaskGuest{}
	r := vmRuntime{cpus: smtHost(), guests: map[string]*guestProcess{"old": {machineSpec: machineSpec{ID: "old", Mode: sharedCPU, CPU: 2}, Instance: g}}, launch: func(b microvm.Boot) (microvm.Instance, error) {
		if !slices.Equal(b.Pins, []int{1}) || !slices.Equal(b.CPUs, []int{1, 5}) {
			t.Fatal("incorrect launch assignment")
		}
		return nil, errors.New("test launch error")
	}}
	_, err := r.launchPlaced(machineSpec{ID: "new", Mode: dedicatedCPU, CPU: 1, Pins: "1"}, microvm.Boot{})
	if err == nil || len(g.masks) != 2 || slices.Contains(g.masks[0], 5) || !slices.Equal(g.masks[1], r.cpus.Allowed) {
		t.Fatal("failed launch leaked CPU reservation", g.masks, err)
	}
}

func TestColdBootPinRecovery(t *testing.T) {
	s := testManager(t)
	s.live.cpus = smtHost()
	guest := func(id, pins string) VM {
		return VM{ID: id, Started: 123, Resources: Resources{2, 1, 4}, Runtime: Runtime{CPUMode: dedicatedCPU, PinnedCPUs: pins, CPUSlots: 4, Phase: "running"}}
	}
	s.VMs = []VM{guest("moved", "8,9"), guest("preserved", "1,2"), guest("full", "10,11")}
	if err := s.restorePins(); err != nil {
		t.Fatal(err)
	}
	if s.VMs[0].PinnedCPUs != "0,3" || s.VMs[1].PinnedCPUs != "1,2" || s.VMs[2].Started != 0 || s.VMs[2].Phase != "failed" {
		t.Fatal(s.VMs)
	}
}
