// Shared dashboard and bearer API policy.
package main

import (
	"crypto/rand"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

//go:embed static
var web embed.FS

type Resources struct {
	CPU  int `json:"vcpus"`
	RAM  int `json:"ramGiB"`
	Disk int `json:"diskGiB"`
}
type Account struct {
	Role       string   `json:"role,omitempty"`
	Suspended  bool     `json:"suspended,omitempty"`
	MaxCPUMode string   `json:"maxCpuMode,omitempty"`
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Email      string   `json:"email"`
	Tail       string   `json:"tail"`
	Keys       []string `json:"keys"`
	Domains    []string `json:"domains"`
	Reserved   [3]bool  `json:"reserved"`
	Resources
}
type Runtime struct {
	Detached     bool   `json:"tailnetDetached,omitempty"`
	DiskBytes    int64  `json:"diskBytes,omitempty"`
	DiskReady    bool   `json:"diskReady,omitempty"`
	DiskPolicy   string `json:"diskPolicy,omitempty"`
	CopyMethod   string `json:"copyMethod,omitempty"`
	Restart      string `json:"restartPolicy,omitempty"`
	Attempts     int    `json:"restartAttempts,omitempty"`
	RetryAt      int64  `json:"retryAt,omitempty"`
	LastExit     string `json:"lastExit,omitempty"`
	Init         string `json:"initialization,omitempty"`
	GuestVersion int    `json:"guestVersion,omitempty"`
	KeyStatus    string `json:"keyStatus,omitempty"`
	Filesystem   string `json:"filesystem,omitempty"`

	CPUMode    string `json:"cpuMode"`
	PinnedCPUs string `json:"pinnedCpus,omitempty"`
	CPUSlots   int    `json:"cpuSlots,omitempty"`
	PrivateIP  string `json:"privateIp,omitempty"`
	Phase      string `json:"phase,omitempty"`
	Problem    string `json:"problem,omitempty"`
	HostKey    string `json:"hostKey,omitempty"`
}
type VM struct {
	Runtime
	SSHKeyFingerprint string `json:"sshKeyFingerprint,omitempty"`
	ID                string `json:"id"`
	Name              string `json:"name"`
	Image             string `json:"image"`
	Account           string `json:"account"`
	IP                string `json:"ip"`
	Created           int64  `json:"created"`
	Started           int64  `json:"started"`
	Expires           int64  `json:"expires"`
	Resources
}
type Image struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	OS      string   `json:"os"`
	Version string   `json:"version"`
	Size    string   `json:"size"`
	Cached  bool     `json:"cached"`
	Owner   string   `json:"owner"`
	Source  string   `json:"source"`
	History []string `json:"history"`
}
type Target struct {
	VM   string `json:"vm"`
	Port int    `json:"port"`
}
type Route struct {
	ID      string   `json:"id"`
	Account string   `json:"account"`
	Host    string   `json:"host"`
	Path    string   `json:"path"`
	Targets []Target `json:"targets"`
}
type Event struct {
	Time    int64  `json:"time"`
	Account string `json:"account"`
	Kind    string `json:"kind"`
	Subject string `json:"subject"`
	Ref     string `json:"ref"`
}
type Token struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Account string `json:"account"`
	Created int64  `json:"created"`
}
type State struct {
	DiskLimits DiskLimits     `json:"diskLimits"`
	Archive    []Archived     `json:"archive,omitempty"`
	Startup    *startupStatus `json:"startup,omitempty"`
	Agents     []Grant        `json:"agents"`
	Host       string         `json:"host"`
	Factor     int            `json:"factor"`
	Reserve    Resources      `json:"reserve"`
	Accounts   []Account      `json:"accounts"`
	VMs        []VM           `json:"vms"`
	Images     []Image        `json:"images"`
	Routes     []Route        `json:"routes"`
	Events     []Event        `json:"events"`
	Tokens     []Token        `json:"tokens"`
}
type Preview = Manager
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

func (s *Manager) reset() {
	now := time.Now().Unix()
	s.requests = map[string]VM{}
	s.credentials = map[string]*access{}
	s.next = 30
	s.State = State{
		DiskLimits: defaultDiskLimits, Host: "atlas-01", Factor: 2, Reserve: Resources{4, 8, 128},
		Accounts: []Account{
			{"", false, dedicatedCPU, owner, "Oliver Kofoed", "oliver@example.com", "oliver.ts.net", []string{"MacBook Pro"}, []string{"atlas.example.com"}, [3]bool{}, Resources{96, 384, 6000}},
			{"", false, reservedCPU, "alex", "Alex Jensen", "alex@example.com", "alex.ts.net", []string{"Workstation"}, []string{"studio.example.com"}, [3]bool{true, true, true}, Resources{12, 64, 1000}},
		},
		Images: []Image{
			{"debian-stable", "Debian 13", "Debian", "13.2", "438 MB", true, "", "Catalog", []string{"13.1"}},
			{"ubuntu-lts", "Ubuntu 24.04 LTS", "Ubuntu", "24.04.3", "682 MB", true, "", "Catalog", nil},
			{"alpine", "Alpine Linux", "Alpine", "3.22", "89 MB", true, "", "Catalog", nil},
			{"fedora", "Fedora Server", "Fedora", "43", "724 MB", false, "", "Catalog", nil},
			{"devbox", "Devbox", "Debian", "1.0", "2.3 GB", true, owner, "VM snapshot", nil},
		},
		Routes: []Route{
			{"site", owner, "app.atlas.example.com", "/", []Target{{"vm-11", 8080}, {"vm-14", 8080}}},
			{"api", owner, "app.atlas.example.com", "/api", []Target{{"vm-12", 3000}}},
			{"studio", "alex", "studio.example.com", "/", []Target{{"vm-16", 8000}}},
		},
		Tokens: []Token{{"c7a290", "CI deployments", owner, now - 345600}},
	}
	for i, r := range []struct {
		name                         string
		image, cpu, ram, disk, hours int
	}{
		{"web-01", 1, 4, 16, 80, 293}, {"api-production", 0, 8, 32, 120, 204}, {"postgres-main", 0, 8, 64, 500, 451}, {"web-02", 1, 4, 16, 80, 293}, {"build-runner", 2, 4, 8, 64, 4}, {"design-studio", 1, 4, 16, 200, 73}, {"worker-01", 0, 8, 32, 96, 123}, {"redis-cache", 2, 2, 8, 32, 200}, {"dev-sandbox", 4, 4, 16, 128, 0}, {"media-server", 0, 6, 32, 500, 190}, {"ci-runner", 2, 2, 4, 60, 0}, {"analytics", 1, 8, 64, 1024, 322},
	} {
		account := owner
		if i == 5 || i == 9 {
			account = "alex"
		}
		started := now - int64(r.hours)*3600 - 935
		if r.hours == 0 {
			started = 0
		}
		v := VM{Runtime{}, "", fmt.Sprintf("vm-%d", 11+i), r.name, s.Images[r.image].ID, account, fmt.Sprintf("100.82.14.%d", 11+i), now - int64(r.hours+120)*3600, started, 0, Resources{r.cpu, r.ram, r.disk}}
		if i == 4 {
			v.Expires = now + 7200
		}
		s.VMs = append(s.VMs, v)
	}
	s.normalizeModes()
	for i, k := range []string{"Started", "Route published", "Stopped", "Rebooted", "Created", "Image cached", "Started", "Stopped", "Started"} {
		v := s.VMs[[]int{4, 1, 8, 0, 5, 7, 3, 10, 6}[i]]
		e := Event{now - int64([]int{15335, 16800, 24200, 28800, 347000, 372000, 410000, 601200, 810000}[i]), v.Account, k, v.Name, v.ID}
		if i == 1 {
			e.Subject = "app.atlas.example.com/api"
		}
		if i == 5 {
			e.Subject = "Alpine Linux"
		}
		s.Events = append(s.Events, e)
	}
}
func makeID() string { b := make([]byte, 6); rand.Read(b); return fmt.Sprintf("%x", b) }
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
func (s *Manager) expire() error {
	before := len(s.VMs)
	for _, v := range slices.Clone(s.VMs) {
		if v.Expires != 0 && v.Expires <= time.Now().Unix() {
			s.removeVM(v, "Expired")
		}
	}
	if before != len(s.VMs) {
		return s.saveInventory()
	}
	return nil
}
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

type Action struct {
	DiskLimits *DiskLimits `json:"diskLimits,omitempty"`
	KeyNames   []string    `json:"keyNames"`
	issuer     string
	source     string
	DiskPolicy string `json:"diskPolicy"`
	Restart    string `json:"restartPolicy"`
	UserData   string `json:"userData"`

	CPUMode      string `json:"cpuMode"`
	Enabled      *bool  `json:"enabled"`
	staged       string
	size         int64
	ClientID     string `json:"clientId"`
	Tag          string `json:"tag"`
	SHA          string `json:"sha256"`
	URL          string `json:"url"`
	upload       string
	SSHPublicKey string  `json:"sshPublicKey"`
	Grant        Grant   `json:"grant"`
	Op           string  `json:"op"`
	ID           string  `json:"id"`
	Actor        string  `json:"actor"`
	Name         string  `json:"name"`
	Value        string  `json:"value"`
	TTL          string  `json:"ttl"`
	Image        string  `json:"image"`
	Public       bool    `json:"public"`
	Factor       int     `json:"factor"`
	Person       Account `json:"person"`
	Route        Route   `json:"route"`
	Resources
}

var hostname = regexp.MustCompile("^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$")

func domain(d string) bool {
	if len(d) > 253 || !strings.Contains(d, ".") {
		return false
	}
	for _, part := range strings.Split(d, ".") {
		if !hostname.MatchString(part) {
			return false
		}
	}
	return true
}
func (s *Manager) apply(q Action) (any, error) {
	if s.live != nil {
		return s.realAction(q)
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
func (s *Manager) applyAction(q Action) (any, error) {
	now := time.Now().Unix()
	missing := errors.New("Resource not found")
	q.Name = strings.TrimSpace(q.Name)
	if s.live != nil && q.Op == "account" && q.Person.ID == "" {
		q.Person.Tail = ""
		q.Person.Domains = []string{}
		q.Person.Keys = []string{}
	}
	if q.Actor == "" {
		q.Actor = owner
	}
	who := slices.IndexFunc(s.Accounts, func(a Account) bool { return a.ID == q.Actor })
	if who < 0 {
		return nil, missing
	}
	a := &s.Accounts[who]
	if a.Suspended {
		return nil, errors.New("account suspended")
	}
	admin := s.isAdmin(q.Actor)
	can := func(id string) bool { return admin || id == a.ID }
	switch q.Op {
	case "startup":
		if !admin || q.Enabled == nil {
			return nil, errors.New("only server admins can change startup")
		}
		if s.live == nil {
			s.Startup = &startupStatus{Enabled: *q.Enabled}
			return nil, nil
		}
		if err := s.live.startup.set(*q.Enabled); err != nil {
			return nil, err
		}
		s.record("Updated boot settings", s.Host, q.Actor, "")
		return nil, nil
	case "resize":
		return s.resize(q, admin)
	case "restart-policy":
		return s.policy(q, admin)
	case "suspend":
		return s.suspend(q, admin)
	case "clone":
		if err := s.prepareClone(&q); err != nil {
			return nil, err
		}
		return s.applyAction(q)
	case "cpu-mode":
		return s.changeCPU(q.ID, a.ID, q.CPUMode, admin)
	case "create":
		if err := q.checkOptions(); err != nil {
			return nil, err
		}
		if q.CPUMode == "" {
			q.CPUMode = a.defaultMode()
		}
		if err := a.permits(q.CPUMode); err != nil {
			return nil, err
		}
		if !hostname.MatchString(q.Name) {
			return nil, errors.New("Use a lowercase VM name with letters, digits and internal hyphens")
		}
		for _, v := range s.VMs {
			if v.Account == a.ID && v.Name == q.Name {
				return nil, errors.New("VM name already in use")
			}
		}
		img := slices.IndexFunc(s.Images, func(m Image) bool { return m.ID == q.Image && (m.Owner == "" || m.Owner == a.ID) })
		if img < 0 && q.source == "" {
			return nil, errors.New("Select an available image")
		}
		if q.CPU < 1 || q.CPU > 64 || q.RAM < 1 || q.RAM > 512 || q.Disk < 4 || q.Disk > 8192 {
			return nil, errors.New("Check VM sizing. Minimum disk is 4 GiB")
		}
		expiry := int64(0)
		if q.TTL != "" {
			d, err := time.ParseDuration(q.TTL)
			if err != nil || d < time.Second {
				return nil, errors.New("Invalid lifetime")
			}
			expiry = now + int64(d.Seconds())
		}
		fingerprint := ""
		if q.SSHPublicKey != "" {
			line := strings.TrimSpace(q.SSHPublicKey)
			pub, _, opts, rest, err := ssh.ParseAuthorizedKey([]byte(line))
			if err != nil || len(opts) > 0 || len(rest) > 0 || strings.ContainsAny(line, "\r\n") {
				return nil, errors.New("Provide a single OpenSSH public key without options")
			}

			fingerprint = ssh.FingerprintSHA256(pub)
		}
		v := VM{Runtime{}, fingerprint, "vm-" + strconv.Itoa(s.next), q.Name, q.Image, a.ID, fmt.Sprintf("100.82.%d.%d", 14+s.next/250, 1+s.next%250), now, now, expiry, q.Resources}
		v.CPUMode = q.CPUMode
		v.Restart = q.Restart
		v.DiskPolicy = q.DiskPolicy
		if q.UserData != "" {
			v.Init = "pending"
		}
		if err := s.place(&v); err != nil {
			return nil, err
		}
		if err := s.capacity(s.Accounts, append(slices.Clone(s.VMs), v), s.Reserve, s.Factor); err != nil {
			return nil, err
		}
		if s.live != nil {
			v.ID = "vm-" + makeID()
			v.IP = ""
			v.Phase = "starting"
		} else if img >= 0 && !s.Images[img].Cached {
			s.Images[img].Cached = true
			s.record("Image cached", s.Images[img].Name, a.ID, "")
		}
		s.next++
		s.VMs = append([]VM{v}, s.VMs...)
		s.record("Created", v.Name, a.ID, v.ID)
		return v, nil
	case "start", "stop", "reboot", "delete":
		for i, v := range s.VMs {
			if v.ID == q.ID && can(v.Account) {
				if s.live != nil {
					return s.changePower(i, q.Op)
				}
				if q.Op == "delete" {
					s.removeVM(v, "Deleted")
					return nil, nil
				}
				if q.Op == "stop" {
					v.releaseCPU()
				} else {
					v.Started = now
					if err := s.place(&v); err != nil {
						return nil, err
					}
				}
				list := slices.Clone(s.VMs)
				list[i] = v
				if err := s.capacity(s.Accounts, list, s.Reserve, s.Factor); err != nil {
					return nil, err
				}
				s.VMs = list
				s.record(map[string]string{"start": "Started", "stop": "Stopped", "reboot": "Rebooted"}[q.Op], v.Name, v.Account, v.ID)
				return v, nil
			}
		}
		return nil, missing
	case "cache", "update", "remove-image":
		for i, m := range s.Images {
			if m.ID == q.ID && (m.Owner == a.ID || m.Owner == "" && (admin || q.Op == "cache")) {
				switch q.Op {
				case "remove-image":
					if m.Source == "Catalog" {
						s.Images[i].Cached = false
					} else {
						s.Images = slices.Delete(s.Images, i, i+1)
					}
				case "cache":
					s.Images[i].Cached = true
				case "update":
					s.Images[i].History = append([]string{m.Version}, m.History...)
					s.Images[i].Version = strings.Split(m.Version, "+")[0] + "+" + strconv.Itoa(len(m.History)+2)
				}
				s.record(map[string]string{"cache": "Image cached", "update": "Image updated", "remove-image": "Image removed"}[q.Op], m.Name, a.ID, "")
				return nil, nil
			}
		}
		return nil, missing
	case "import", "snapshot":
		if q.Name == "" {
			return nil, errors.New("Name the image")
		}
		for _, m := range s.Images {
			if strings.EqualFold(q.Name, m.Name) {
				return nil, errors.New("Image name already taken")
			}
		}
		m := Image{makeID(), q.Name, "Custom", "1.0", "950 MB", true, a.ID, "Import", nil}
		if q.Public && admin {
			m.Owner = ""
		}
		if q.Op == "snapshot" {
			ix := slices.IndexFunc(s.VMs, func(v VM) bool { return v.ID == q.ID && v.Account == a.ID })
			if ix < 0 {
				return nil, missing
			}
			m.Source = "VM snapshot"
			m.Size = "2.1 GB"
			for _, im := range s.Images {
				if im.ID == s.VMs[ix].Image {
					m.OS = im.OS
				}
			}
		}
		s.Images = append(s.Images, m)
		s.record("Image added", m.Name, a.ID, "")
	case "publish":
		r := q.Route
		r.Account = a.ID
		if !domain(r.Host) || !slices.ContainsFunc(a.Domains, func(d string) bool { return d == r.Host || strings.HasSuffix(r.Host, "."+d) }) {
			return nil, errors.New("Choose a connected domain")
		}
		if !strings.HasPrefix(r.Path, "/") || strings.ContainsAny(r.Path, " ?#") || len(r.Targets) == 0 {
			return nil, errors.New("Add a path and at least one target")
		}
		for _, t := range r.Targets {
			if t.Port < 1 || t.Port > 65535 || !slices.ContainsFunc(s.VMs, func(v VM) bool { return v.ID == t.VM && v.Account == a.ID }) {
				return nil, errors.New("Invalid VM or port")
			}
		}
		ix := -1
		for i, x := range s.Routes {
			if x.ID == r.ID && x.Account == a.ID {
				ix = i
			} else if x.Host == r.Host && x.Path == r.Path {
				return nil, errors.New("Route already exists")
			}
		}
		if ix < 0 {
			r.ID = makeID()
			s.Routes = append(s.Routes, r)
		} else {
			s.Routes[ix] = r
		}
		s.record("Route published", r.Host+r.Path, a.ID, "")
	case "unpublish":
		for i, r := range s.Routes {
			if r.ID == q.ID && r.Account == a.ID {
				s.Routes = slices.Delete(s.Routes, i, i+1)
				s.record("Route removed", r.Host+r.Path, a.ID, "")
				return nil, nil
			}
		}
		return nil, missing
	case "account":
		if !admin {
			return nil, missing
		}
		p := q.Person
		if p.Role != "" && p.Role != "member" && p.Role != "admin" {
			return nil, errors.New("choose member or admin")
		}
		if p.Name == "" || !strings.Contains(p.Email, "@") {
			return nil, errors.New("Enter a name and email")
		}
		list := slices.Clone(s.Accounts)
		for _, x := range list {
			if strings.EqualFold(x.Email, p.Email) && x.ID != p.ID {
				return nil, errors.New("An account already uses this email")
			}
		}
		hadAdmin := false
		if p.ID == "" {
			p.ID = makeID()
			list = append(list, p)
		} else {
			i := slices.IndexFunc(list, func(x Account) bool { return x.ID == p.ID })
			if i < 0 {
				return nil, missing
			}
			hadAdmin = list[i].Role == "admin"
			if p.Role != "" {
				if s.isOwner(p.ID) || p.ID == q.Actor && p.Role != "admin" {
					return nil, errors.New("you cannot change this account's role")
				}
				list[i].Role = p.Role
			}
			list[i].Name = p.Name
			list[i].Email = p.Email
			list[i].Resources = p.Resources
			list[i].Reserved = p.Reserved
			list[i].MaxCPUMode = p.MaxCPUMode
		}
		if err := s.capacity(list, s.VMs, s.Reserve, s.Factor); err != nil {
			return nil, err
		}
		s.Accounts = list
		s.record("Account saved", p.Name, p.ID, "")
		if p.Role == "admin" && !hadAdmin {
			s.record("Granted server admin", p.Email, q.Actor, "")
		} else if p.Role == "member" && hadAdmin {
			s.record("Revoked server admin", p.Email, q.Actor, "")
		}
	case "host":
		if !admin || !hostname.MatchString(q.Name) || q.Factor < 1 || q.Factor > 4 {
			return nil, errors.New("Invalid server configuration")
		}
		if err := s.checkCapacity(s.Accounts, s.VMs, q.Resources, q.Factor, q.Disk != s.Reserve.Disk); err != nil {
			return nil, err
		}
		if q.DiskLimits != nil {
			if err := q.DiskLimits.validate(); err != nil {
				return nil, err
			}
			s.DiskLimits = *q.DiskLimits
		}
		s.Host = q.Name
		s.Reserve = q.Resources
		s.Factor = q.Factor
		s.record("Server updated", q.Name, a.ID, "")
	case "domain", "key", "tail", "remove-domain", "remove-key":
		switch q.Op {
		case "domain":
			if !domain(q.Name) {
				return nil, errors.New("Enter a valid domain")
			}
			for _, x := range s.Accounts {
				if slices.Contains(x.Domains, q.Name) {
					return nil, errors.New("Domain already connected")
				}
			}
			a.Domains = append(a.Domains, q.Name)
		case "remove-domain":
			for _, r := range s.Routes {
				if r.Account == a.ID && (r.Host == q.Name || strings.HasSuffix(r.Host, "."+q.Name)) {
					return nil, errors.New("Remove this domain’s routes first")
				}
			}
			a.Domains = slices.DeleteFunc(a.Domains, func(d string) bool { return d == q.Name })
		case "key":
			if q.Name == "" || slices.Contains(a.Keys, q.Name) {
				return nil, errors.New("Use a unique key name")
			}
			a.Keys = append(a.Keys, q.Name)
		case "remove-key":
			a.Keys = slices.DeleteFunc(a.Keys, func(k string) bool { return k == q.Name })
		case "tail":
			if q.Name != "" && !domain(q.Name) {
				return nil, errors.New("Enter a valid tailnet name")
			}
			a.Tail = q.Name
		}
		s.record("Connection updated", q.Name, a.ID, "")
	case "open-agent":
		return s.openAgent(a, q.ID)
	case "agent":
		if q.Name != "" && q.Grant.Count == 0 {
			return s.createAgent(a, q.Name)
		}
		return s.newGrant(a.ID, q.Grant)
	case "revoke-agent":
		for i, g := range s.Agents {
			if g.ID == q.ID && a.ID == g.Account && g.Revoked == 0 {
				s.invalidate(g.ID)
				s.Agents[i].Revoked = now
				s.Agents[i].secret = ""
				s.record("Agent revoked", g.Name, a.ID, "")
				return nil, nil
			}
		}
		return nil, missing
	case "token":
		if q.Name == "" {
			return nil, errors.New("Enter a token name")
		}
		t := Token{makeID(), q.Name, a.ID, now}
		s.Tokens = append(s.Tokens, t)
		s.record("Token created", t.Name, a.ID, "")
		return s.issue(t.ID, a.ID, nil), nil
	case "revoke":
		for _, t := range s.Tokens {
			if t.Account == a.ID && t.ID == q.ID {
				s.invalidate(t.ID)
			}
		}
		s.Tokens = slices.DeleteFunc(s.Tokens, func(t Token) bool { return t.ID == q.ID && t.Account == a.ID })
		s.record("Token revoked", q.ID, a.ID, "")
	case "reset":
		if !admin {
			return nil, missing
		}
		s.reset()
	default:
		return nil, errors.New("Unknown preview action")
	}
	return nil, nil
}
func (s *Manager) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if s.live != nil {
		s.liveAPI(w, r, whois)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	s.Lock()
	defer s.Unlock()
	if err := s.expire(); err != nil {
		reject(w, 500, "Could not save expired machines")
		return
	}
	out := json.NewEncoder(w)
	if strings.HasPrefix(r.URL.Path, "/v1/vms") {
		s.vmAPI(w, r)
		return
	}
	if r.Header.Get("Authorization") != "" || r.Header.Get("X-VMAN-Preview") != "1" && r.Header.Get("X-VMAN") != "1" {
		reject(w, 403, "Dashboard only")
		return
	}
	if r.Method == "GET" {
		switch r.URL.Path {
		case "/v1/state":
			out.Encode(s.State)

		default:
			http.NotFound(w, r)
		}
		return
	}
	if r.Method != "POST" || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") || r.URL.Path != "/v1/action" {
		http.Error(w, "Invalid request", 400)
		return
	}
	var q Action
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536)).Decode(&q); err != nil {
		http.Error(w, "Invalid JSON", 400)
		return
	}
	key := r.Header.Get("Idempotency-Key")

	if q.idempotent() && key != "" {
		key = q.Actor + "/" + q.Op + "/" + q.ID + "/" + key
		if v, ok := s.requests[key]; ok {
			out.Encode(v)
			return
		}
	}
	result, err := s.apply(q)
	if err != nil {
		w.WriteHeader(422)
		out.Encode(map[string]string{"error": err.Error()})
		return
	}
	if q.idempotent() && key != "" {
		s.requests[key] = result.(VM)
	}
	out.Encode(result)
}
func preview() {
	s := &Preview{}
	s.reset()
	dir := defaultMachinesDir
	if dir == "" {
		dir = os.Getenv("VMAN_MACHINES_DIR")
	}
	if err := s.openInventory(dir); err != nil {
		log.Fatal(err)
	}
	if s.inventory != nil {
		defer s.inventory.Close()
		log.Printf("Preview machine inventory: %s", dir)
	}
	mux := http.NewServeMux()
	mux.Handle("/v1/", s)
	d, _ := fs.Sub(web, "static/dist")
	mux.Handle("/", http.FileServer(http.FS(d)))
	port := os.Getenv("VMAN_PORT")
	if port == "" {
		port = "4321"
	}
	listener, err := net.Listen("tcp", "127.0.0.1:"+port)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("VMAN preview http://%s", listener.Addr())
	log.Fatal(http.Serve(listener, mux))
}

func (q Action) idempotent() bool { return q.Op == "create" || q.Op == "resize" || q.Op == "clone" }
