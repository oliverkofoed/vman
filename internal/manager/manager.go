package manager

import (
	"fmt"
	"os"
	"slices"
	"sync"
	"time"
)

type Manager struct {
	disconnect func(string)
	terminals  terminalState
	live       *production
	inventory  *os.File
	sync.Mutex
	State
	next        int
	credentials map[string]*access
	requests    map[string]VM
}

const owner = "oliver"
const liveOwner = "owner"

func (s *Manager) record(kind, subject, account, id string) {
	s.Events = append([]Event{{time.Now().Unix(), account, kind, subject, id}}, s.Events...)
}

func (s *Manager) removeVM(v VM, reason string) {
	s.archiveVM(v, reason)
	for _, a := range s.credentials {
		delete(a.machines, v.ID)
	}
	s.VMs = slices.DeleteFunc(s.VMs, func(m VM) bool { return m.ID == v.ID })
	for i := range s.Routes {
		r := &s.Routes[i]
		r.Targets = slices.DeleteFunc(r.Targets, func(t Target) bool { return t.VM == v.ID })
	}
	s.Routes = slices.DeleteFunc(s.Routes, func(r Route) bool { return len(r.Targets) == 0 })
	s.record(reason, v.Name, v.Account, v.ID)
}

func (s *Manager) apply(q Action) (any, error) {
	if s.live != nil {
		return s.applyLiveAction(q)
	}
	result, err := s.applyAction(q)
	if err != nil || s.inventory == nil {
		return result, err
	}
	switch q.Op {
	case "agent", "open-agent", "revoke-agent", "token", "revoke":
		return result, nil
	}
	if err = s.saveInventory(); err != nil {
		return nil, fmt.Errorf("could not save machine inventory: %w", err)
	}
	return result, nil
}
