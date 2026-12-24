package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net/netip"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
	"vman/internal/microvm"
	"vman/internal/seed"
)

func randomSecret() string { b := make([]byte, 32); rand.Read(b); return hex.EncodeToString(b) }
func publicKey(k string) (string, error) {
	k = strings.TrimSpace(k)
	pub, _, opts, rest, e := ssh.ParseAuthorizedKey([]byte(k))
	if e != nil || len(opts) > 0 || len(rest) > 0 || strings.ContainsAny(k, "\r\n") {
		return "", errors.New("use a single OpenSSH public key without options")
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pub))), nil
}
func (s *Manager) realAction(q Action) (any, error) {
	q.Name = strings.TrimSpace(q.Name)
	if q.Actor == "" || q.Op == "reset" {
		return nil, errors.New("denied")
	}
	l := s.live
	p := s.profile(q.Actor)
	if s.suspended(q.Actor) {
		return nil, errors.New("account suspended")
	}
	if q.Op == "clone" {
		if err := s.prepareClone(&q); err != nil {
			return nil, err
		}
	}
	switch q.Op {
	case "cache", "update", "remove-image", "import", "snapshot":
		return s.imageAction(q)
	case "account":
		if q.Person.ID != "" {
			for _, a := range s.Accounts {
				if a.ID == q.Person.ID && !strings.EqualFold(q.Person.Email, a.Email) {
					return nil, errors.New("an existing login cannot be reassigned")
				}
			}
		}
	case "device":
		v := s.find(q.ID)
		if v == nil || v.Account != q.Actor || q.Enabled == nil || !s.stopped(v) || v.GuestVersion < 2 || p.Client == "" {
			return nil, errors.New("stop a v2 guest in your account to manage its tailnet device")
		}
		vmPlan := l.Plans[v.ID]
		if *q.Enabled {
			if _, pending := l.Pending["device-"+v.ID]; pending {
				return nil, errors.New("waiting for Tailscale to confirm removal")
			}
			v.Detached = false
			s.record("Tailnet enrollment enabled", v.Name, v.Account, v.ID)
		} else {
			if vmPlan.Node != "" {
				l.Pending["device-"+v.ID] = removal{Node: vmPlan.Node, NodeVerified: vmPlan.NodeVerified, IP: v.IP, Client: p.Client, Secret: p.Secret, Hostname: nodeName(v.Name, v.ID), Tag: p.Tag}
			}
			vmPlan.Node = ""
			vmPlan.NodeVerified = false
			vmPlan.NameSynced = false
			v.IP = ""
			v.Detached = true
			s.record("Tailnet removal requested", v.Name, v.Account, v.ID)
		}
		return *v, nil
	case "key":
		k, e := publicKey(q.SSHPublicKey)
		if e != nil {
			return nil, e
		}
		if len(p.Keys) >= 64 {
			return nil, errors.New("too many public keys")
		}
		if _, e = s.applyAction(q); e != nil {
			return nil, e
		}
		p.Keys[q.Name] = k
		return nil, nil
	case "remove-key":
		key := p.Keys[q.Name]
		s.withdrawKey(q.Actor, q.Name, key)
		delete(p.Keys, q.Name)
	case "tail":
		for _, v := range s.VMs {
			if v.Account == q.Actor {
				return nil, errors.New("delete this account's VMs before changing tailnets")
			}
		}
		if q.Name != "" {
			if !domain(q.Name) || !strings.HasPrefix(q.Tag, "tag:") || !hostname.MatchString(strings.TrimPrefix(q.Tag, "tag:")) || q.ClientID == "" || q.Value == "" {
				return nil, errors.New("provide a tailnet domain, OAuth credentials and a tag")
			}
			if _, e := tsToken(q.ClientID, q.Value); e != nil {
				return nil, e
			}
		}
		p.Client = q.ClientID
		p.Secret = q.Value
		p.Tag = q.Tag
	case "domain", "remove-domain", "publish", "unpublish":
		return s.routeAction(q)
	case "create":
		if l.unavailable != "" {
			return nil, errors.New(l.unavailable)
		}
		if q.Disk < 4 || q.Disk > 8192 || int64(q.Disk)<<30 > s.diskBudget(q.Actor) {
			return nil, errors.New("insufficient account disk capacity")
		}
		if err := q.checkOptions(); err != nil {
			return nil, err
		}
		if q.UserData != "" && q.source == "" && l.Assets[q.Image].GuestVersion < 2 {
			return nil, errors.New("update the catalog image to enable cloud-init")
		}
		if err := s.checkSpace(s.diskCost(q.Disk, q.Image, q.DiskPolicy, q.source)); err != nil {
			return nil, err
		}
		if q.source == "" && l.Assets[q.Image].Bytes > int64(q.Disk)<<30 {
			return nil, errors.New("disk must fit the image")
		}
		keys := []string{}
		grants := []keyGrant{}
		for name, k := range p.Keys {
			if q.KeyNames != nil && !slices.Contains(q.KeyNames, name) {
				continue
			}
			keys = append(keys, k)
			grants = append(grants, keyGrant{Key: k, Name: name})
		}
		if q.SSHPublicKey != "" {
			k, e := publicKey(q.SSHPublicKey)
			if e != nil {
				return nil, e
			}
			keys = append(keys, k)
			grants = append(grants, keyGrant{Key: k, Issuer: q.issuer})
		}
		if len(keys) == 0 {
			return nil, errors.New("add an SSH public key in Settings or supply sshPublicKey")
		}
		result, e := s.applyAction(q)
		if e != nil {
			return nil, e
		}
		v := result.(VM)
		for n := 1; n < 65535; n++ {
			ip := fmt.Sprintf("10.77.%d.%d", n/256, n%256)
			if !slices.ContainsFunc(s.VMs, func(other VM) bool { return other.Account == q.Actor && other.PrivateIP == ip }) {
				v.PrivateIP = ip
				break
			}
		}
		if v.PrivateIP == "" {
			return nil, errors.New("private network exhausted")
		}
		s.find(v.ID).PrivateIP = v.PrivateIP
		l.Plans[v.ID] = &plan{UID: 200000 + s.next, Keys: keys, KeyGrants: grants, UserData: q.UserData, Source: q.source}
		return v, nil
	}
	return s.applyAction(q)
}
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
				if e := s.checkSpace(s.diskCost(v.Disk, v.Image, v.DiskPolicy, p.Source)); e != nil {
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
			if e := s.capacity(s.Accounts, list, s.Reserve, s.Factor); e != nil {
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
						e := r.clean()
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
				l.Pending[id] = removal{Node: p.Node, NodeVerified: p.NodeVerified, IP: v.IP, Client: a.Client, Secret: a.Secret, Hostname: nodeName(v.Name, id), Tag: a.Tag}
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
			headroom := int64(s.Reserve.Disk) << 30
			s.Unlock()
			method, e := makeDisk(src, dest, size, policy, allowSharing, headroom)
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
		boot := microvm.Boot{Resolve: s.resolver(v.Account), Base: l.dir, Disk: s.disk(id), CPU: v.CPU, RAM: v.RAM, UID: p.UID, Seed: seed.Config{ID: id, Name: nodeName(v.Name, id), Secret: randomSecret(), Keys: slices.Clone(p.Keys), UserData: p.UserData, DetachTailnet: v.Detached}}
		active := spec(*v, p)
		a := *s.profile(v.Account)
		enroll := a.Client != "" && p.Node == "" && !v.Detached
		s.Unlock()
		var e error
		if enroll {
			boot.Seed.AuthKey, e = a.enroll()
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
		validNode := len(report.Node) > 3 && hostname.MatchString(strings.ToLower(report.Node)) &&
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

// Called with the manager locked and the VM's lifecycle job active.
// Drop the lock for provider calls and reload plan pointers afterwards.
func (s *Manager) syncNodeName(v VM) error {
	p := s.live.Plans[v.ID]
	a := *s.profile(v.Account)
	node, verified := p.Node, p.NodeVerified
	expected := nodeName(v.Name, v.ID)
	s.Unlock()
	access, err := tsToken(a.Client, a.Secret)
	var d tailDevice
	if err == nil {
		d, err = lookupNode(access, node, expected, a.Tag, v.IP, verified)
	}
	s.Lock()
	if err != nil {
		return err
	}
	p = s.live.Plans[v.ID]
	if !verified {
		// Commit before the rename so a crash cannot strand the device.
		p.NodeVerified = true
		s.checkpoint()
	}
	// Preserve names already customized by a tailnet administrator.
	if s.find(v.ID).Phase != "running" {
		return nil
	}
	if d.label() == expected {
		s.Unlock()
		err = setNodeName(access, node, v.Name)
		s.Lock()
		if err != nil {
			return err
		}
	}
	s.live.Plans[v.ID].NameSynced = true
	s.checkpoint()
	return nil
}

func nodeName(name, id string) string { return name[:min(46, len(name))] + "-" + id }

func (s *Manager) resolver(account string) microvm.Resolve {
	return func(host string) (netip.Addr, microvm.Instance) {
		s.Lock()
		defer s.Unlock()
		for _, v := range s.VMs {
			if v.Account == account && (v.Name+".vman" == host || v.PrivateIP == host) && v.Phase == "running" {
				ip, _ := netip.ParseAddr(v.PrivateIP)
				return ip, s.live.running[v.ID]
			}
		}
		return netip.Addr{}, nil
	}
}

func (l *production) ackExit(id string) {
	if l.remote != nil {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		l.remote.call(ctx, runtimeRequest{Op: "ack", ID: id})
	}
}
