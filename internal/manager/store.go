package manager

import (
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"vman/internal/identity"
	"vman/internal/microvm"
	"vman/internal/providers"
	"vman/internal/storage"
)

type credential struct {
	ID, Account, Secret string
	Machines            map[string]bool
}

type profile struct {
	Keys                map[string]string
	Client, Secret, Tag string
	Zones               map[string]providers.Zone
}

type plan struct {
	Source, UserData string
	SizeChange       *diskChange
	KeyGrants        []keyGrant
	Allocations      []Allocation
	HealthySince     int64

	UID          int
	Keys         []string
	Node         string
	NodeVerified bool
	NameSynced   bool
	nameRetry    time.Time
	Provisioned  bool
}

type private struct {
	Profiles map[string]*profile
	Plans    map[string]*plan
	Assets   map[string]asset
	Pending  map[string]providers.Removal
}

type snapshot struct {
	State       State
	Next        int
	Credentials map[string]credential
	Requests    map[string]VM
	Private     private
}

type production struct {
	runtimeBuild  *processInfo
	lastHeartbeat time.Time
	exits         map[string]bool
	transfers     int64

	cpus    cpuTopology
	startup *startupConfig
	remote  *runtimeClient
	private
	dir         string
	capacity    Resources
	db          *sql.DB
	lock        *os.File
	box         cipher.AEAD
	running     map[string]microvm.Instance
	busy        map[string]bool
	last        map[string]sample
	healthy     map[string]bool
	launch      func(microvm.Boot) (microvm.Instance, error)
	downloads   map[string]chan struct{}
	uploads     chan struct{}
	address     string
	unavailable string
}

func (s *Manager) profile(id string) *profile {
	p := s.live.Profiles[id]
	if p == nil {
		p = &profile{Keys: map[string]string{}, Zones: map[string]providers.Zone{}}
		s.live.Profiles[id] = p
	}
	return p
}

func (s *Manager) encode() ([]byte, error) {
	creds := make(map[string]credential)
	for k, a := range s.credentials {
		c := credential{ID: a.id, Account: a.account, Machines: a.machines}
		if a.grant != nil {
			c.Secret = a.grant.secret
		}
		creds[k] = c
	}
	return json.Marshal(snapshot{s.State, s.next, creds, s.requests, s.live.private})
}

func (s *Manager) restore(b []byte) error {
	var d snapshot
	d.State.DiskLimits = defaultDiskLimits
	if err := json.Unmarshal(b, &d); err != nil {
		return err
	}
	if len(d.State.Accounts) == 0 || d.State.Accounts[0].ID != liveOwner || d.Next < 1 || d.Private.Plans == nil {
		return errors.New("invalid VMAN store")
	}
	s.State = d.State
	s.normalizeModes()
	s.next = d.Next
	s.live.private = d.Private
	s.requests = d.Requests
	s.credentials = map[string]*access{}
	for k, c := range d.Credentials {
		a := &access{id: c.ID, account: c.Account, machines: c.Machines}
		if c.Secret != "" {
			for i, g := range s.Agents {
				if g.ID == c.ID {
					g.secret = c.Secret
					s.Agents[i] = g
					a.grant = &g
					break
				}
			}
			if a.grant == nil {
				return errors.New("agent record missing")
			}
		}
		s.credentials[k] = a
	}
	return nil
}

func (s *Manager) save() error {
	b, e := s.encode()
	if e != nil {
		return e
	}
	l := s.live
	nonce := make([]byte, l.box.NonceSize())
	if _, e = rand.Read(nonce); e != nil {
		return e
	}
	_, e = l.db.Exec("INSERT OR REPLACE INTO inventory(id,data) VALUES(1,?)", l.box.Seal(nonce, nonce, b, nil))
	return e
}

func (l *production) close() {
	if l.db != nil {
		l.db.Close()
	}
	l.lock.Close()
}

func openStore(dir, email string, capacity Resources) (*Manager, error) {
	if !filepath.IsAbs(dir) {
		return nil, errors.New("use an absolute machine directory")
	}
	resolved, e := filepath.EvalSymlinks(dir)
	if e != nil || resolved != dir {
		return nil, errors.New("machine directory missing or symlinked")
	}
	lock, e := os.Open(dir)
	if e != nil {
		return nil, e
	}
	l := &production{dir: dir, downloads: map[string]chan struct{}{}, uploads: make(chan struct{}, 2), capacity: capacity, lock: lock, launch: microvm.Launch, running: map[string]microvm.Instance{}, busy: map[string]bool{}, last: map[string]sample{}, healthy: map[string]bool{}}
	ok := false
	defer func() {
		if !ok {
			l.close()
		}
	}()
	if e = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); e != nil {
		return nil, errors.New("machine directory in use")
	}
	info, e := lock.Stat()
	if e != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		return nil, errors.New("machine directory must be private and owned by the VMAN user")
	}
	for _, sub := range []string{"images", "disks", "bin", "tunnels", "tmp", "catalog"} {
		if e = os.MkdirAll(dir+"/"+sub, 0700); e != nil {
			return nil, e
		}
	}
	// Exclusive controller lock means no disk copy or image transfer can still
	// be writing these uncommitted staging files.
	for _, pattern := range []string{"disks/.disk-*", "images/.incoming-*", "tmp/.incoming-*", "tmp/upload-*"} {
		paths, _ := filepath.Glob(dir + "/" + pattern)
		for _, path := range paths {
			if e = os.Remove(path); e != nil && !os.IsNotExist(e) {
				return nil, e
			}
		}
	}
	l.db, l.box, e = storage.Open(dir)
	if e != nil {
		return nil, e
	}
	s := &Manager{live: l}
	var data []byte
	e = l.db.QueryRow("SELECT data FROM inventory WHERE id=1").Scan(&data)
	if e == sql.ErrNoRows {
		if !strings.Contains(email, "@") {
			return nil, errors.New("first run requires --owner with a Tailscale login email")
		}
		l.private = private{map[string]*profile{}, map[string]*plan{}, map[string]asset{}, map[string]providers.Removal{}}
		s.credentials = map[string]*access{}
		s.requests = map[string]VM{}
		s.next = 1
		host, _ := os.Hostname()
		host = strings.ToLower(strings.Split(host, ".")[0])
		if !identity.Hostname.MatchString(host) {
			host = "vman"
		}
		reserve := Resources{capacity.CPU / 16, capacity.RAM / 8, capacity.Disk / 10}
		s.State = State{DiskLimits: defaultDiskLimits, Host: host, Factor: 1, Reserve: reserve, VMs: []VM{}, Images: []Image{}, Routes: []Route{}, Events: []Event{}, Agents: []Grant{}, Tokens: []Token{}, Accounts: []Account{{ID: liveOwner, Name: strings.Split(email, "@")[0], Email: email, Keys: []string{}, Domains: []string{}, Resources: Resources{capacity.CPU - reserve.CPU, capacity.RAM - reserve.RAM, capacity.Disk - reserve.Disk}}}}
	} else {
		if e != nil {
			return nil, e
		}
		n := l.box.NonceSize()
		if len(data) < n {
			return nil, errors.New("truncated inventory")
		}
		b, e := l.box.Open(nil, data[:n], data[n:], nil)
		if e != nil {
			return nil, e
		}
		if e = s.restore(b); e != nil {
			return nil, e
		}
		if email != "" && !strings.EqualFold(s.Accounts[0].Email, email) {
			return nil, errors.New("owner does not match the existing store")
		}
	}
	for _, v := range s.VMs {
		s.reconcileKeys(v, l.Plans[v.ID])
	}
	if e = s.migrateSamples(); e != nil {
		return nil, e
	}
	if e = s.catalog(); e != nil {
		return nil, e
	}
	if e = s.save(); e != nil {
		return nil, e
	}
	ok = true
	return s, nil
}
