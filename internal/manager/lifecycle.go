package manager

import (
	"context"
	"errors"
	"log"
	"slices"
	"sync"
	"time"
)

func (s *Manager) changePower(i int, op string) (any, error) {
	v := &s.VMs[i]
	if s.isSource(v.ID) || v.Phase == "resizing" || s.live.busy[v.ID] && v.Phase == "stopped" {
		return nil, errors.New("disk operation in progress")
	}
	if v.Phase == "deleting" {
		return nil, errors.New("deletion in progress")
	}
	switch op {
	case "delete":
		v.Phase = "deleting"
	case "stop":
		if v.Started == 0 {
			return *v, nil
		}
		v.RetryAt = 0
		v.Phase = "stopping"
	case "start", "reboot":
		if s.live.unavailable != "" {
			return nil, errors.New(s.live.unavailable)
		}
		if v.Phase == "stopping" || v.Phase == "rebooting" {
			return nil, errors.New("wait for the current operation")
		}
		if v.Started != 0 && op == "start" && v.Phase != "backoff" {
			return *v, nil
		}
		if v.Started == 0 {
			if p := s.live.Plans[v.ID]; p != nil && !p.Provisioned {
				if p.Source != "" {
					src := s.find(p.Source)
					if src == nil || !s.stopped(src) {
						return nil, errors.New("clone needs its stopped source")
					}
				}
				if e := s.checkProvision(v.Disk, v.Image, v.DiskPolicy, p.Source); e != nil {
					return nil, e
				}
			}
			list := slices.Clone(s.VMs)
			list[i].Started = time.Now().Unix()
			for _, a := range s.Accounts {
				if a.ID == v.Account {
					if err := a.permits(v.CPUMode); err != nil {
						return nil, err
					}
				}
			}
			if err := s.place(&list[i]); err != nil {
				return nil, err
			}
			if e := s.checkCapacity(s.Accounts, list, s.Reserve, s.Factor, false); e != nil {
				return nil, e
			}
			*v = list[i]
		}
		v.Attempts = 0
		v.RetryAt = 0
		v.Started = time.Now().Unix()
		v.Phase = "starting"
		v.Problem = ""
		if op == "reboot" && s.live.running[v.ID] != nil {
			v.Phase = "rebooting"
		}
	}
	s.record(map[string]string{"stop": "Stop requested", "start": "Started", "reboot": "Rebooted", "delete": "Delete requested"}[op], v.Name, v.Account, v.ID)
	return *v, nil
}

func (s *Manager) checkpoint() {
	if err := s.save(); err != nil {
		log.Fatal("cannot persist VMAN state: ", err)
	}
}

func (s *Manager) run(ctx context.Context) {
	var jobs sync.WaitGroup
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	l := s.live
	s.Lock()
	for i := range s.VMs {
		v := &s.VMs[i]
		switch v.Phase {
		case "deleting", "stopped", "failed", "resizing", "backoff":
		case "stopping":
			if l.running[v.ID] == nil {
				v.Phase = "stopped"
				v.releaseCPU()
			}
		default:
			if l.running[v.ID] != nil {
				continue
			}
			if l.exits[v.ID] && v.Phase != "rebooting" {
				s.guestExit(v, time.Now().Unix())
				continue
			}
			v.Phase = "starting"
			v.Started = time.Now().Unix()
		}
	}
	s.checkpoint()
	s.Unlock()
	for id := range l.exits {
		l.ackExit(id)
	}
	jobs.Add(1)
	go func() { defer jobs.Done(); s.monitorHost(ctx) }()
	iteration := 0
	for {
		s.Lock()
		changed := false
		now := time.Now().Unix()
		for i := range s.VMs {
			v := &s.VMs[i]
			if v.Expires != 0 && v.Expires <= now && v.Phase != "deleting" && v.Phase != "resizing" {
				v.Phase = "deleting"
				changed = true
			}
		}
		if changed {
			s.checkpoint()
		}
		for _, v := range s.VMs {
			id := v.ID
			if iteration%5 == 0 {
				if p := l.Plans[id]; p != nil {
					n := len(p.KeyGrants)
					s.reconcileKeys(v, p)
					if n != len(p.KeyGrants) {
						s.checkpoint()
					}
				}
			}
			if v.Phase == "backoff" && v.RetryAt > now {
				continue
			}
			if v.Phase == "deleting" && s.isSource(id) {
				continue
			}
			if l.busy[id] || v.Phase == "stopped" || v.Phase == "failed" {
				continue
			}
			if m := l.running[id]; m != nil && v.Phase == "running" && iteration%10 != 0 && v.KeyStatus != "pending" {
				select {
				case <-m.Done():
				default:
					continue
				}
			}
			l.busy[id] = true
			jobs.Add(1)
			go func() { defer jobs.Done(); s.step(id); s.Lock(); delete(l.busy, id); s.Unlock() }()
		}
		if iteration%30 == 0 {
			for id, r := range l.Pending {
				if !l.busy[id] {
					l.busy[id] = true
					jobs.Add(1)
					go func() {
						defer jobs.Done()
						e := r.Clean()
						s.Lock()
						defer s.Unlock()
						delete(l.busy, id)
						if e == nil {
							delete(l.Pending, id)
							s.checkpoint()
						}
					}()
				}
			}
		}
		if iteration%3600 == 0 {
			l.db.Exec("DELETE FROM samples WHERE t<?", now-30*86400)
			s.purgeArchive(now)
			s.Events = filter(s.Events, func(e Event) bool { return e.Time >= now-30*86400 })
		}
		s.Unlock()
		iteration++
		select {
		case <-ticker.C:
		case <-ctx.Done():
			jobs.Wait()
			if l.remote != nil {
				return
			}
			for _, m := range l.running {
				jobs.Add(1)
				go func() { defer jobs.Done(); m.Stop() }()
			}
			jobs.Wait()
			return
		}
	}
}

func (l *production) ackExit(id string) {
	if l.remote != nil {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		l.remote.call(ctx, runtimeRequest{Op: "ack", ID: id})
	}
}
