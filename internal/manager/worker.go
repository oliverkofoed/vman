package manager

import (
	"context"
	"errors"
	"log"
	"net/netip"
	"os"
	"slices"
	"strings"
	"time"

	"vman/internal/identity"
	"vman/internal/microvm"
	"vman/internal/providers"
	"vman/internal/seed"
	"vman/internal/storage"
)

func (s *Manager) step(id string) {
	s.Lock()
	defer s.Unlock()
	l := s.live
	v := s.find(id)
	if v == nil {
		return
	}
	p := l.Plans[id]
	if v.Phase == "resizing" {
		s.resizeDisk(v, p)
		return
	}
	if !s.retryDue(v) {
		return
	}
	fail := func(err error) {
		v := s.find(id)
		if v == nil || v.Phase == "deleting" {
			return
		}
		v.releaseCPU()
		v.Phase = "failed"
		v.Problem = err.Error()
		s.record("Failed", v.Name, v.Account, id)
		s.checkpoint()
	}
	m := l.running[id]
	if v.Phase == "stopping" || v.Phase == "deleting" || v.Phase == "rebooting" {
		if m != nil {
			s.Unlock()
			stopErr := m.Stop()
			s.Lock()
			if stopErr != nil {
				s.find(id).Problem = "Waiting for runtime to confirm shutdown"
				return
			}
			delete(l.running, id)
			l.ackExit(id)
			delete(l.last, id)
			v = s.find(id)
			p = l.Plans[id]
		}
		switch v.Phase {
		case "deleting":
			if e := remove(s.disk(id)); e != nil {
				v.Problem = e.Error()
				return
			}
			remove(l.dir + "/" + id + ".log")
			if p.Node != "" {
				a := s.profile(v.Account)
				l.Pending[id] = providers.Removal{Node: p.Node, NodeVerified: p.NodeVerified, IP: v.IP, Client: a.Client, Secret: a.Secret, Hostname: nodeName(v.Name, id), Tag: a.Tag}
			}
			reason := "Deleted"
			if v.Expires != 0 && v.Expires <= time.Now().Unix() {
				reason = "Expired"
			}
			s.removeVM(*v, reason)
			delete(l.Plans, id)
			s.pruneDNS()

		case "rebooting":
			v.Phase = "starting"
			v.Started = time.Now().Unix()
		default:
			v.releaseCPU()
			v.Phase = "stopped"
			s.record("Stopped", v.Name, v.Account, id)
		}
		s.checkpoint()
		return
	}
	if m == nil {
		if l.unavailable != "" {
			fail(errors.New(l.unavailable))
			return
		}
		if !p.Provisioned {
			if p.Source != "" && (s.find(p.Source) == nil || s.find(p.Source).Phase != "stopped") {
				fail(errors.New("clone source unavailable"))
				return
			}
			source := p.Source
			if source == "" {
				if e := s.cache(v.Image, false); e != nil {
					fail(e)
					return
				}
			}
			v = s.find(id)
			if v.Phase != "starting" {
				return
			}
			src, dest, size := s.imagePath(v.Image), s.disk(id), int64(v.Disk)<<30
			if source != "" {
				src = s.disk(source)
			}
			policy := v.DiskPolicy
			if policy == "" {
				policy = "thin"
			}
			// Sharing blocks with a guaranteed source would break its write guarantee.
			allowSharing := source == "" || s.find(source).DiskPolicy != "guaranteed"
			headroom := s.diskFloor()
			s.Unlock()
			method, e := storage.MakeDisk(src, dest, size, policy, allowSharing, headroom)
			s.Lock()
			v = s.find(id)
			p = l.Plans[id]
			if e != nil {
				fail(e)
				return
			}
			p.Source = ""
			v.CopyMethod = method
			p.Provisioned = true
			s.checkpoint()
			if v.Phase != "starting" {
				return
			}
		} else if _, err := os.Stat(s.disk(id)); err != nil {
			fail(errors.New("VM disk missing"))
			return
		}
		s.reconcileKeys(*v, p)
		boot := microvm.Boot{Resolve: s.resolver(v.Account), Base: l.dir, Disk: s.disk(id), CPU: v.CPU, RAM: v.RAM, UID: p.UID, Seed: seed.Config{ID: id, Name: nodeName(v.Name, id), Secret: identity.NewSecret(), Keys: slices.Clone(p.Keys), UserData: p.UserData, DetachTailnet: v.Detached}}
		active := spec(*v, p)
		a := *s.profile(v.Account)
		enroll := a.Client != "" && p.Node == "" && !v.Detached
		s.Unlock()
		var e error
		if enroll {
			boot.Seed.AuthKey, e = providers.Enroll(a.Client, a.Secret, a.Tag)
		}
		if e == nil && l.remote != nil {
			res, _, err := l.remote.call(context.Background(), runtimeRequest{Op: "boot", Spec: active, Seed: boot.Seed})
			if err != nil && res.Error == "" {
				// A lost acknowledgement may mean a running VM. Keep its disk
				// reserved until the runtime confirms the guest state.
				s.Lock()
				l.running[id] = l.remote.guest(id)
				s.find(id).Problem = "Waiting for runtime to confirm boot"
				return
			}
			e = err
			if e == nil {
				m = l.remote.guest(id)
			}
		} else if e == nil {
			m, e = l.launch(boot)
		}
		s.Lock()
		if e != nil {
			fail(e)
			return
		}
		l.running[id] = m
		return
	}
	select {
	case <-m.Done():
		delete(l.running, id)
		s.guestExit(v, time.Now().Unix())
		s.checkpoint()
		l.ackExit(id)
		return
	default:
	}
	targets := []Target{}
	for _, r := range s.Routes {
		for _, t := range r.Targets {
			if t.VM == id {
				targets = append(targets, t)
			}
		}
	}
	s.reconcileKeys(*v, p)
	keys := slices.Clone(p.Keys)
	s.Unlock()
	report, e := m.Report()
	if e == nil && report.Version >= 2 && report.KeyRevision != keyRevision(keys) {
		if pushKeys(m, keys) == nil {
			report.KeyRevision = keyRevision(keys)
		}
	}
	health := map[string]bool{}
	for _, t := range targets {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		conn, err := m.Dial(ctx, t.Port)
		cancel()
		if err == nil {
			conn.Close()
		}
		health[t.key()] = err == nil
	}
	s.Lock()
	v = s.find(id)
	p = l.Plans[id]
	for k, h := range health {
		l.healthy[k] = h
	}
	if v.Phase != "starting" && v.Phase != "running" {
		return
	}
	if e != nil {
		p.HealthySince = 0
		if time.Now().Unix()-v.Started > 120 && v.Problem == "" {
			v.Problem = "Guest service unreachable. Check the VM console log."
			s.checkpoint()
		}
		return
	}
	s.measure(*v, report)
	before, oldNode := *v, p.Node
	v.Phase = "running"
	v.Problem = ""
	if p.HealthySince == 0 {
		p.HealthySince = time.Now().Unix()
	}
	if time.Now().Unix()-p.HealthySince >= 600 {
		v.Attempts = 0
	}
	if report.Version >= 2 && report.Init != "" {
		p.UserData = ""
	}
	v.GuestVersion = report.Version
	v.Filesystem = report.Filesystem
	v.Init = report.Init
	if v.Init == "failed" {
		v.Problem = "Initialization failed. Check the guest cloud-init logs."
	}
	if report.Version < 2 {
		v.KeyStatus = "unsupported"
	} else if report.KeyRevision == keyRevision(p.Keys) {
		v.KeyStatus = "applied"
	} else {
		v.KeyStatus = "pending"
	}
	if k, err := publicKey(report.HostKey); err == nil {
		v.HostKey = k
	}
	if !v.Detached && s.profile(v.Account).Client != "" {
		ip, err := netip.ParseAddr(report.IP)
		validNode := len(report.Node) > 3 && identity.Hostname.MatchString(strings.ToLower(report.Node)) &&
			(!p.NodeVerified || p.Node == report.Node)
		if err == nil && netip.MustParsePrefix("100.64.0.0/10").Contains(ip) && validNode {
			v.IP = report.IP
			p.Node = report.Node
		} else {
			v.IP = ""
			v.Problem = "Waiting for tailnet enrollment"
		}
	}
	if before != *v || oldNode != p.Node {
		s.checkpoint()
	}
	if v.IP != "" && p.Node != "" && !p.NameSynced && time.Now().After(p.nameRetry) {
		p.nameRetry = time.Now().Add(time.Minute)
		if err := s.syncNodeName(*v); err != nil {
			log.Printf("Tailscale naming for %s will retry: %v", id, err)
		}
	}
}
