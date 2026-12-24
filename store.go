package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	_ "modernc.org/sqlite"
	"vman/internal/microvm"
	"vman/internal/seed"
)

type credential struct {
	ID, Account, Secret string
	Machines            map[string]bool
}
type profile struct {
	Keys                map[string]string
	Client, Secret, Tag string
	Zones               map[string]zone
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
	Pending  map[string]removal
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
		p = &profile{Keys: map[string]string{}, Zones: map[string]zone{}}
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
	keyPath := dir + "/master.key"
	key, e := os.ReadFile(keyPath)
	if os.IsNotExist(e) {
		if _, err := os.Stat(dir + "/vman.db"); !os.IsNotExist(err) {
			return nil, errors.New("missing master.key")
		}
		key = make([]byte, 32)
		rand.Read(key)
		e = os.WriteFile(keyPath, key, 0600)
	}
	if e != nil {
		return nil, e
	}
	block, e := aes.NewCipher(key)
	if e != nil {
		return nil, e
	}
	if l.box, e = cipher.NewGCM(block); e != nil {
		return nil, e
	}
	if l.db, e = sql.Open("sqlite", dir+"/vman.db"); e != nil {
		return nil, e
	}
	l.db.SetMaxOpenConns(1)
	_, e = l.db.Exec(`PRAGMA temp_store=MEMORY;
 CREATE TABLE IF NOT EXISTS inventory(id INTEGER PRIMARY KEY,data BLOB NOT NULL);
 CREATE TABLE IF NOT EXISTS host_samples(step INTEGER, metric INTEGER, t INTEGER, total REAL, capacity REAL, parts BLOB, PRIMARY KEY(step,metric,t)) WITHOUT ROWID;
 CREATE TABLE IF NOT EXISTS samples(vm TEXT,t INTEGER,step INTEGER,cpu REAL,ram REAL,disk REAL,rx REAL,tx REAL,rd REAL,wr REAL, PRIMARY KEY(vm,step,t)) WITHOUT ROWID;`)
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
		l.private = private{map[string]*profile{}, map[string]*plan{}, map[string]asset{}, map[string]removal{}}
		s.credentials = map[string]*access{}
		s.requests = map[string]VM{}
		s.next = 1
		host, _ := os.Hostname()
		host = strings.ToLower(strings.Split(host, ".")[0])
		if !hostname.MatchString(host) {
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

var historySteps = [...]int64{15, 360, 2520, 10800}

type sample struct {
	at     time.Time
	report seed.Report
}

func (s *Manager) measure(v VM, r seed.Report) {
	now := time.Now()
	l := s.live
	old := l.last[v.ID]
	l.last[v.ID] = sample{now, r}
	var values [7]float64
	delta := func(a, b uint64) float64 {
		if a < b || old.at.IsZero() {
			return 0
		}
		return float64(a-b) / now.Sub(old.at).Seconds() / 1e6
	}
	p := old.report
	if p.CPU > 0 && r.CPU > p.CPU && r.Busy >= p.Busy {
		values[0] = min(100, 100*float64(r.Busy-p.Busy)/float64(r.CPU-p.CPU))
	}
	values[1] = min(100, 100*float64(r.RAM)/float64(v.RAM<<30))
	values[2] = min(100, 100*float64(r.Disk)/float64(v.Disk<<30))
	values[3] = delta(r.RX, p.RX) * 8
	values[4] = delta(r.TX, p.TX) * 8
	values[5] = delta(r.Read, p.Read)
	values[6] = delta(r.Write, p.Write)
	tx, e := l.db.Begin()
	if e != nil {
		return
	}
	defer tx.Rollback()
	for _, step := range historySteps {
		_, e = tx.Exec(`INSERT INTO samples VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(vm,step,t) DO UPDATE SET cpu=max(cpu,excluded.cpu),ram=max(ram,excluded.ram),disk=max(disk,excluded.disk),rx=max(rx,excluded.rx),tx=max(tx,excluded.tx),rd=max(rd,excluded.rd),wr=max(wr,excluded.wr),cores=max(cores,excluded.cores),memory=max(memory,excluded.memory),used=max(used,excluded.used)`, v.ID, now.Unix()/step*step, step, values[0], values[1], values[2], values[3], values[4], values[5], values[6], values[0]*float64(v.CPU)/100, values[1]*float64(v.RAM)/100, values[2]*float64(v.Disk)/100)
		if e != nil {
			return
		}
		if _, e = tx.Exec("DELETE FROM samples WHERE vm=? AND step=? AND t<?", v.ID, step, now.Unix()-step*241); e != nil {
			return
		}
	}
	tx.Commit()
}
func (s *Manager) history(vms []VM) map[string]map[string][][11]float64 {
	h := map[string]map[string][][11]float64{}
	for _, v := range vms {
		m := map[string][][11]float64{}
		h[v.ID] = m
		rows, e := s.live.db.Query("SELECT step,t,cpu,ram,disk,rx,tx,rd,wr,cores,memory,used FROM samples WHERE vm=? ORDER BY step,t", v.ID)
		if e != nil {
			continue
		}
		for rows.Next() {
			var p [11]float64
			var step int
			if rows.Scan(&step, &p[0], &p[1], &p[2], &p[3], &p[4], &p[5], &p[6], &p[7], &p[8], &p[9], &p[10]) == nil {
				key := fmt.Sprint(step)
				m[key] = append(m[key], p)
			}
		}
		rows.Close()
	}
	return h
}
func filter[T any](items []T, keep func(T) bool) []T {
	out := make([]T, 0, len(items))
	for _, item := range items {
		if keep(item) {
			out = append(out, item)
		}
	}
	return out
}
func (s *Manager) view(id string) any {
	st := s.State
	st.Archive = nil
	admin := s.isAdmin(id)
	var host hostHistory
	var diag *serverDiagnostics
	free, diskErr := freeBytes(s.live.dir)
	space := s.diskSpace(free, diskErr, "")
	if admin {
		diag = s.diagnostics(time.Now(), space)
		host = s.live.hostHistory()
		st.Startup = s.live.startup.status()
	}
	allow := func(a string) bool { return a == id || admin }
	st.Accounts = filter(st.Accounts, func(a Account) bool { return allow(a.ID) })
	st.Events = filter(st.Events, func(a Event) bool { return allow(a.Account) })
	st.VMs = filter(st.VMs, func(a VM) bool { return allow(a.Account) })
	st.Images = filter(st.Images, func(a Image) bool { return a.Owner == "" || a.Owner == id })
	st.Routes = filter(st.Routes, func(a Route) bool { return a.Account == id })
	st.Agents = filter(st.Agents, func(a Grant) bool { return a.Account == id })
	st.Tokens = filter(st.Tokens, func(a Token) bool { return a.Account == id })
	for i := range st.VMs {
		v := &st.VMs[i]
		if f, e := os.Stat(s.disk(v.ID)); e == nil {
			if stat, ok := f.Sys().(*syscall.Stat_t); ok {
				v.DiskBytes = stat.Blocks * 512
			}
			v.DiskReady = f.Size() == int64(v.Disk)<<30 && v.Phase != "resizing"
		}
	}
	health := map[string]bool{}
	for _, r := range st.Routes {
		for _, t := range r.Targets {
			health[t.key()] = s.live.healthy[t.key()]
		}
	}
	return struct {
		State
		Actor        string             `json:"actor"`
		HostHistory  hostHistory        `json:"hostHistory,omitempty"`
		Diagnostics  *serverDiagnostics `json:"diagnostics,omitempty"`
		Admin        bool               `json:"admin"`
		WholeCores   int                `json:"wholeCores"`
		Hardware     [3]int             `json:"hardware"`
		History      any                `json:"history"`
		Health       any                `json:"health"`
		Address      string             `json:"address"`
		Unavailable  string             `json:"unavailable"`
		DiskPressure string             `json:"diskPressure"`
		FreeBytes    int64              `json:"freeBytes"`
	}{st, id, host, diag, admin, len(s.live.cpus.Cores), s.live.capacity.values(), s.history(st.VMs), health, s.live.address, s.live.unavailable, space.pressure, free}
}
func (s *Manager) find(id string) *VM {
	i := slices.IndexFunc(s.VMs, func(v VM) bool { return v.ID == id })
	if i < 0 {
		return nil
	}
	return &s.VMs[i]
}
