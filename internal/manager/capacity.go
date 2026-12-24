package manager

import (
	"fmt"
)

func (r Resources) values() [3]int { return [3]int{r.CPU, r.RAM, r.Disk} }
func (s *Manager) capacity(accounts []Account, vms []VM, reserve Resources, factor int) error {
	return s.checkCapacity(accounts, vms, reserve, factor, true)
}

// A controller restart, a power change or a compute-only resize must still
// work if the host now has less free space than the saved disk allocations.
func (s *Manager) checkCapacity(accounts []Account, vms []VM, reserve Resources, factor int, checkDisk bool) error {
	hardware := [3]int{64, 512, 8192}
	if s.live != nil {
		hardware = s.live.capacity.values()
	}
	for i, physical := range hardware {
		if i == 2 && !checkDisk {
			continue
		}
		label := []string{"vCPU", "GiB RAM", "GiB disk"}[i]
		host := reserve.values()[i]
		if host < 0 || host >= physical {
			return fmt.Errorf("Invalid host reservation for %s", label)
		}
		pool := physical - host
		shared := 0
		for _, a := range accounts {
			limit := a.values()[i]
			if limit < 1 || limit > 100000000 {
				return fmt.Errorf("Set a positive %s limit", label)
			}
			used := 0
			if i == 2 && s.live != nil {
				var total int64
				for _, m := range s.Images {
					if m.Source != "Catalog" && (m.Owner == a.ID || m.Owner == "" && a.ID == liveOwner) {
						total += s.live.Assets[m.ID].Bytes
					}
				}
				used = int((total + (1 << 30) - 1) >> 30)
			}
			for _, v := range vms {
				if v.Account == a.ID && (v.Started > 0 || i == 2) {
					used += v.values()[i]
				}
			}
			if used > limit {
				return fmt.Errorf("%s needs %d more %s than the account limit", a.Name, used-limit, label)
			}
			if i == 0 {
				held, usedShared, err := cpuUsage(a, vms)
				if err != nil {
					return err
				}
				pool -= held
				shared += usedShared
			} else if a.Reserved[i] {
				pool -= limit
			} else {
				shared += used
			}
		}
		if i == 0 {
			pool *= factor
		}
		if pool < 0 {
			return fmt.Errorf("Reserved %s exceeds usable capacity", label)
		}
		if shared > pool {
			return fmt.Errorf("Shared pool is short by %d %s", shared-pool, label)
		}
	}
	return nil
}
