package manager

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	sharedCPU    = "shared"
	reservedCPU  = "reserved"
	dedicatedCPU = "dedicated"
)

func modeRank(mode string) int {
	switch mode {
	case sharedCPU:
		return 1
	case reservedCPU:
		return 2
	case dedicatedCPU:
		return 3
	}
	return 0
}

func (a Account) maxMode() string {
	if a.ID == liveOwner || a.ID == owner {
		return dedicatedCPU
	}
	if a.MaxCPUMode != "" {
		return a.MaxCPUMode
	}
	if a.Reserved[0] {
		return reservedCPU
	}
	return sharedCPU
}

func (a Account) defaultMode() string {
	if a.Reserved[0] {
		return reservedCPU
	}
	return sharedCPU
}

func (a Account) permits(mode string) error {
	if modeRank(mode) == 0 {
		return errors.New("choose shared, reserved or dedicated for cpuMode")
	}
	if modeRank(mode) > modeRank(a.maxMode()) {
		return fmt.Errorf("this account cannot use %s CPUs", mode)
	}
	return nil
}

// CPU numbers are logical Linux CPU IDs. A dedicated vCPU owns an entire
// sibling group and runs on its first thread. Only complete groups qualify.
type cpuCore struct {
	Node    int
	Threads []int
}

type cpuTopology struct {
	Allowed []int
	Cores   []cpuCore
}

func virtualTopology(n int) cpuTopology {
	var t cpuTopology
	for i := 0; i < n; i++ {
		t.Allowed = append(t.Allowed, i)
		t.Cores = append(t.Cores, cpuCore{Threads: []int{i}})
	}
	return t
}

func (s *Manager) topology() cpuTopology {
	if s.live == nil {
		return virtualTopology(64)
	}
	return s.live.cpus
}

func cpuList(text string) ([]int, error) {
	var ids []int
	for _, part := range strings.Split(strings.TrimSpace(text), ",") {
		first, last, ok := strings.Cut(part, "-")
		if !ok {
			last = first
		}
		a, e := strconv.Atoi(first)
		b, f := strconv.Atoi(last)
		if e != nil || f != nil || a < 0 || b < a || b > 65535 || len(ids) > 0 && ids[len(ids)-1] >= a {
			return nil, errors.New("invalid CPU list")
		}
		for id := a; id <= b; id++ {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func cpuString(ids []int) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.Itoa(id)
	}
	return strings.Join(parts, ",")
}

func (t cpuTopology) group(first int) []int {
	for _, c := range t.Cores {
		if c.Threads[0] == first {
			return c.Threads
		}
	}
	return nil
}

// Pack each VM into the smallest NUMA node with enough free cores. If it
// cannot fit on a single node, fill the largest remaining node first.
func (t cpuTopology) selectCores(n int, busy map[int]bool) (string, int, error) {
	nodes := map[int][]cpuCore{}
	for _, c := range t.Cores {
		if !busy[c.Threads[0]] {
			nodes[c.Node] = append(nodes[c.Node], c)
		}
	}
	var pins []int
	slots := 0
	for len(pins) < n {
		need := n - len(pins)
		best, size := -1, 0
		for node, cs := range nodes {
			count := len(cs)
			if size == 0 || count == size && node < best || size < need && count > size || count >= need && count < size {
				best, size = node, count
			}
		}
		if size == 0 {
			return "", 0, errors.New("not enough complete, free cores for dedicated CPUs")
		}
		for _, c := range nodes[best][:min(size, need)] {
			pins = append(pins, c.Threads[0])
			slots += len(c.Threads)
		}
		delete(nodes, best)
	}
	slices.Sort(pins)
	return cpuString(pins), slots, nil
}

func (s *Manager) place(v *VM) error {
	v.PinnedCPUs = ""
	v.CPUSlots = 0
	if v.CPUMode != dedicatedCPU || v.Started == 0 {
		return nil
	}
	busy := map[int]bool{}
	for _, u := range s.VMs {
		if u.ID == v.ID || u.Started == 0 || u.CPUMode != dedicatedCPU {
			continue
		}
		ids, e := cpuList(u.PinnedCPUs)
		if e != nil {
			return e
		}
		for _, id := range ids {
			busy[id] = true
		}
	}
	var err error
	v.PinnedCPUs, v.CPUSlots, err = s.topology().selectCores(v.CPU, busy)
	return err
}

func (v *VM) releaseCPU() {
	v.Started = 0
	v.PinnedCPUs = ""
	v.CPUSlots = 0
}

// A reserved account has already paid for its full vCPU quota. Only the
// extra SMT siblings of its dedicated guests consume additional host slots.
func cpuUsage(a Account, vms []VM) (held, shared int, err error) {
	if a.MaxCPUMode != "" && modeRank(a.MaxCPUMode) == 0 {
		return 0, 0, errors.New("unknown CPU permission")
	}
	if a.Reserved[0] && a.maxMode() == sharedCPU {
		return 0, 0, errors.New("reserved accounts require reserved CPU permission")
	}
	if a.Reserved[0] {
		held = a.CPU
	}
	for _, v := range vms {
		if v.Account != a.ID || v.Started == 0 {
			continue
		}
		mode := v.CPUMode
		if mode == "" {
			mode = a.defaultMode()
		}
		if err := a.permits(mode); err != nil {
			return 0, 0, fmt.Errorf("%s uses %s CPUs. Stop it before changing permissions", v.Name, mode)
		}
		if mode == dedicatedCPU {
			if v.CPUSlots < v.CPU {
				return 0, 0, errors.New("missing dedicated CPU assignment")
			}
			held += v.CPUSlots - v.CPU
		}
		if !a.Reserved[0] {
			if mode == sharedCPU {
				shared += v.CPU
			} else {
				held += v.CPU
			}
		}
	}
	return held, shared, nil
}

func (s *Manager) normalizeModes() {
	for i := range s.VMs {
		v := &s.VMs[i]
		if v.DiskPolicy == "" {
			v.DiskPolicy = "thin"
		}
		if v.Restart == "" {
			v.Restart = "manual"
		}
		if v.CPUMode != "" {
			continue
		}
		for _, a := range s.Accounts {
			if a.ID == v.Account {
				v.CPUMode = a.defaultMode()
				break
			}
		}
	}
}

func (s *Manager) changeCPU(id, actor, mode string, admin bool) (VM, error) {
	v := s.find(id)
	if v == nil || (!admin && v.Account != actor) {
		return VM{}, errors.New("VM not found")
	}
	if v.Started != 0 || s.live != nil && v.Phase != "stopped" && v.Phase != "failed" {
		return VM{}, errors.New("stop the VM before changing its CPU mode")
	}
	for _, a := range s.Accounts {
		if a.ID == v.Account {
			if err := a.permits(mode); err != nil {
				return VM{}, err
			}
			v.CPUMode = mode
			s.record("CPU mode changed", v.Name, v.Account, v.ID)
			return *v, nil
		}
	}
	return VM{}, errors.New("account not found")
}

// Keep live assignments and valid saved pins. After a hardware or cpuset
// change, reallocate only cold guests whose previous cores no longer fit.
func (s *Manager) restorePins() error {
	topo := s.topology()
	busy := map[int]bool{}
	var pending []*VM
	now := time.Now().Unix()
	for i := range s.VMs {
		v := &s.VMs[i]
		if v.Started == 0 || v.CPUMode != dedicatedCPU {
			continue
		}
		live := s.live.running[v.ID] != nil
		if !live && (v.Phase == "stopping" || v.Phase == "deleting" || v.Expires != 0 && v.Expires <= now) {
			v.releaseCPU()
			continue
		}
		ids, err := cpuList(v.PinnedCPUs)
		valid := err == nil && len(ids) == v.CPU
		slots := 0
		for _, id := range ids {
			n := len(topo.group(id))
			valid = valid && !busy[id] && n > 0
			slots += n
		}
		if valid && slots == v.CPUSlots {
			for _, id := range ids {
				busy[id] = true
			}
			continue
		}
		if live {
			return fmt.Errorf("cannot verify running CPU assignment for %s", v.ID)
		}
		pending = append(pending, v)
	}
	for _, v := range pending {
		pins, cost, err := topo.selectCores(v.CPU, busy)
		if err != nil {
			v.Phase, v.Problem = "failed", err.Error()
			v.releaseCPU()
			s.record("Failed", v.Name, v.Account, v.ID)
			continue
		}
		v.PinnedCPUs, v.CPUSlots = pins, cost
		ids, _ := cpuList(pins)
		for _, id := range ids {
			busy[id] = true
		}
	}
	return nil
}
