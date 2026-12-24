package manager

import (
	"errors"
	"fmt"
	"log"
	"slices"

	"vman/internal/microvm"
)

type cpuPools struct {
	shared, reserved []int
	dedicated        map[string][]int
	pins             map[string][]int
}

func (p cpuPools) mask(s machineSpec) []int {
	switch s.Mode {
	case reservedCPU:
		return p.reserved
	case dedicatedCPU:
		return p.dedicated[s.ID]
	default:
		return p.shared
	}
}

func (t cpuTopology) pools(specs []machineSpec) (cpuPools, error) {
	p := cpuPools{dedicated: map[string][]int{}, pins: map[string][]int{}}
	claimed := map[int]bool{}
	reserved, shared := 0, 0
	for _, s := range specs {
		if s.CPU < 1 || s.CPU > 64 {
			return p, errors.New("invalid VM CPU count")
		}
		switch s.Mode {
		case sharedCPU:
			shared += s.CPU
		case reservedCPU:
			reserved += s.CPU
		case dedicatedCPU:
			ids, e := cpuList(s.Pins)
			if e != nil || len(ids) != s.CPU {
				return p, errors.New("invalid dedicated CPU assignment")
			}
			for _, id := range ids {
				group := t.group(id)
				if len(group) == 0 {
					return p, fmt.Errorf("CPU %d is no longer a complete core", id)
				}
				for _, cpu := range group {
					if claimed[cpu] {
						return p, errors.New("dedicated cores overlap")
					}
					claimed[cpu] = true
					p.dedicated[s.ID] = append(p.dedicated[s.ID], cpu)
				}
			}
			p.pins[s.ID] = ids
		default:
			return p, errors.New("invalid runtime CPU mode")
		}
	}
	for _, cpu := range t.Allowed {
		if claimed[cpu] {
			continue
		}
		if len(p.reserved) < reserved {
			p.reserved = append(p.reserved, cpu)
		} else {
			p.shared = append(p.shared, cpu)
		}
	}
	if len(p.reserved) != reserved || shared > 0 && len(p.shared) == 0 {
		return p, errors.New("insufficient CPUs for running guests")
	}
	return p, nil
}

// All CPU transitions are serialized with launch and removal. Existing
// guests vacate the incoming dedicated cores before the jailer is started.
func (r *vmRuntime) activeCPUs() ([]machineSpec, map[string]microvm.Instance) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var specs []machineSpec
	guests := map[string]microvm.Instance{}
	for id, g := range r.guests {
		if g.Instance == nil {
			continue
		}
		specs = append(specs, g.machineSpec)
		guests[id] = g.Instance
	}
	return specs, guests
}

func applyPools(active []machineSpec, guests map[string]microvm.Instance, p cpuPools) error {
	for _, s := range active {
		if s.Mode == dedicatedCPU {
			continue
		}
		m := guests[s.ID]
		setter, ok := m.(interface{ SetCPUs([]int) error })
		if !ok {
			return errors.New("guest cannot enforce CPU affinity")
		}
		if err := setter.SetCPUs(p.mask(s)); err != nil {
			select {
			case <-m.Done():
				continue
			default:
				return fmt.Errorf("update %s affinity: %w", s.ID, err)
			}
		}
	}
	return nil
}

func (r *vmRuntime) launchPlaced(s machineSpec, b microvm.Boot) (microvm.Instance, error) {
	if len(r.cpus.Allowed) == 0 {
		return nil, errors.New("runtime CPU topology unavailable")
	}
	current, guests := r.activeCPUs()
	before, err := r.cpus.pools(current)
	if err != nil {
		return nil, err
	}
	next, err := r.cpus.pools(append(slices.Clone(current), s))
	if err != nil {
		return nil, err
	}
	b.CPUs, b.Pins = next.mask(s), next.pins[s.ID]
	if err = applyPools(current, guests, next); err == nil {
		var m microvm.Instance
		m, err = r.launch(b)
		if err == nil {
			return m, nil
		}
	}
	return nil, errors.Join(err, applyPools(current, guests, before))
}

func (r *vmRuntime) rebalance() {
	if len(r.cpus.Allowed) == 0 {
		return
	}
	current, guests := r.activeCPUs()
	p, err := r.cpus.pools(current)
	if err == nil {
		err = applyPools(current, guests, p)
	}
	if err != nil {
		log.Printf("CPU pool update failed: %v", err)
	}
}
