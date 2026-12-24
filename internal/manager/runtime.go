package manager

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"vman/internal/identity"
	"vman/internal/microvm"
	"vman/internal/seed"
)

// The runtime owns Firecracker, its logs, and the userspace network. Only
// non-secret identity fields cross the attach boundary back to the controller.
type machineSpec struct {
	Mode, Pins                   string
	ID, Account, Name, PrivateIP string
	UID, CPU, RAM                int
	Expires                      int64
}

func spec(v VM, p *plan) machineSpec {
	return machineSpec{v.CPUMode, v.PinnedCPUs, v.ID, v.Account, v.Name, v.PrivateIP, p.UID, v.CPU, v.RAM, v.Expires}
}

type runtimeRequest struct {
	Op, Session, ID string
	Port            int
	Spec            machineSpec
	Seed            seed.Config
}

type runtimeReply struct {
	Build  *processInfo `json:",omitempty"`
	Exits  []string
	Secret string

	CPUs           *cpuTopology
	Error, Session string
	Missing        bool
	Running        []machineSpec
	Report         seed.Report
}

type guestProcess struct {
	ready chan struct{}
	machineSpec
	microvm.Instance
}

type vmRuntime struct {
	exits map[string]bool

	cpus  cpuTopology
	cpuMu sync.Mutex
	dir   string
	// Attach waits for mutations from a disconnected controller and fences
	// delayed requests from that session before returning the running set.
	gate    sync.RWMutex
	session string
	closing bool
	mu      sync.Mutex
	guests  map[string]*guestProcess
	launch  func(microvm.Boot) (microvm.Instance, error)
}

func (r *vmRuntime) resolve(account string) microvm.Resolve {
	return func(host string) (netip.Addr, microvm.Instance) {
		r.mu.Lock()
		defer r.mu.Unlock()
		for _, g := range r.guests {
			if g.Instance != nil && g.Account == account && (g.Name+".vman" == host || g.PrivateIP == host) {
				return netip.MustParseAddr(g.PrivateIP), g.Instance
			}
		}
		return netip.Addr{}, nil
	}
}

func (r *vmRuntime) boot(q runtimeRequest) error {
	s := q.Spec
	ip, err := netip.ParseAddr(s.PrivateIP)
	if err != nil || !netip.MustParsePrefix("10.77.0.0/16").Contains(ip) || s.Account == "" || !identity.Hostname.MatchString(s.Name) || s.ID != q.Seed.ID || !identity.Hostname.MatchString(s.ID) {
		return errors.New("invalid VM runtime identity")
	}
	if s.Expires != 0 && s.Expires <= time.Now().Unix() {
		return errors.New("VM expired")
	}
	r.cpuMu.Lock()
	defer r.cpuMu.Unlock()
	// Reserve the ID before launching, without blocking DNS and peer traffic
	// for every other machine while Firecracker starts.
	r.mu.Lock()
	if g := r.guests[s.ID]; g != nil {
		r.mu.Unlock()
		<-g.ready
		if g.machineSpec == s && g.Instance != nil {
			return nil
		}
		return errors.New("conflicting VM launch")
	}
	g := &guestProcess{machineSpec: s, ready: make(chan struct{})}
	r.guests[s.ID] = g
	r.mu.Unlock()
	m, err := r.launchPlaced(s, microvm.Boot{Base: r.dir, Disk: r.dir + "/disks/" + s.ID + ".ext4", CPU: s.CPU, RAM: s.RAM, UID: s.UID, Seed: q.Seed, Resolve: r.resolve(s.Account)})
	r.mu.Lock()
	if err == nil {
		delete(r.exits, s.ID)
	}
	g.Instance = m
	if err != nil {
		delete(r.guests, s.ID)
	}
	close(g.ready)
	r.mu.Unlock()
	if err != nil {
		return err
	}
	go func() {
		if s.Expires != 0 {
			t := time.NewTimer(time.Until(time.Unix(s.Expires, 0)))
			defer t.Stop()
			select {
			case <-m.Done():
			case <-t.C:
				m.Stop()
			}
		}
		<-m.Done()
		r.forget(g)
	}()
	return nil
}

func (r *vmRuntime) forget(g *guestProcess) {
	r.cpuMu.Lock()
	defer r.cpuMu.Unlock()
	r.mu.Lock()
	if r.guests[g.ID] != g {
		r.mu.Unlock()
		return
	}
	if r.exits == nil {
		r.exits = map[string]bool{}
	}
	r.exits[g.ID] = true
	delete(r.guests, g.ID)
	r.mu.Unlock()
	r.rebalance()
}

func (r *vmRuntime) handle(q runtimeRequest, res *runtimeReply) (net.Conn, error) {
	if q.Op == "attach-v1" {
		r.gate.Lock()
		defer r.gate.Unlock()
		if r.closing {
			return nil, errors.New("runtime shutting down")
		}
		r.session = identity.NewSecret()
		res.Session = r.session
		build := processBuild()
		res.Build = &build
		res.CPUs = &r.cpus
		r.mu.Lock()
		defer r.mu.Unlock()
		for id := range r.exits {
			res.Exits = append(res.Exits, id)
		}
		for _, g := range r.guests {
			res.Running = append(res.Running, g.machineSpec)
		}
		return nil, nil
	}
	r.gate.RLock()
	defer r.gate.RUnlock()
	if q.Session == "" || r.session != q.Session {
		return nil, errors.New("stale controller session")
	}
	switch q.Op {
	case "ack":
		r.mu.Lock()
		delete(r.exits, q.ID)
		r.mu.Unlock()
		return nil, nil
	case "ping":
		return nil, nil
	case "boot":
		return nil, r.boot(q)
	}
	r.mu.Lock()
	g := r.guests[q.ID]
	r.mu.Unlock()
	if g != nil {
		<-g.ready
	}
	if g == nil || g.Instance == nil {
		res.Missing = true
		return nil, nil
	}
	switch q.Op {
	case "stop":
		if err := g.Stop(); err != nil {
			return nil, err
		}
		r.forget(g)
		return nil, nil
	case "report":
		var e error
		res.Report, e = g.Report()
		return nil, e
	case "service":
		c, secret, e := service(g.Instance)
		res.Secret = secret
		return c, e
	case "dial":
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return g.Dial(ctx, q.Port)
	}
	return nil, errors.New("unknown runtime request")
}

// Each connection carries one request. A successful dial switches to raw
// bytes after the reply, including any data already buffered by the reader.
func (r *vmRuntime) serveConn(c net.Conn) {
	defer c.Close()
	c.SetDeadline(time.Now().Add(45 * time.Second))
	var q runtimeRequest
	if json.NewDecoder(io.LimitReader(c, 1<<20)).Decode(&q) != nil {
		return
	}
	var res runtimeReply
	stream, err := r.handle(q, &res)
	if err != nil {
		res.Error = err.Error()
	}
	if stream != nil {
		defer stream.Close()
	}
	if json.NewEncoder(c).Encode(res) != nil || stream == nil {
		return
	}
	c.SetDeadline(time.Time{})
	go func() {
		io.Copy(stream, c)
		if half, ok := stream.(interface{ CloseWrite() error }); ok {
			half.CloseWrite()
		} else {
			stream.Close()
		}
	}()
	io.Copy(c, stream)
}

func (r *vmRuntime) serve(ctx context.Context, ln net.Listener) error {
	stop := context.AfterFunc(ctx, func() { ln.Close() })
	defer stop()
	for {
		c, e := ln.Accept()
		if e != nil {
			if ctx.Err() == nil {
				return e
			}
			break
		}
		go r.serveConn(c)
	}
	r.gate.Lock()
	r.closing = true
	r.session = ""
	r.mu.Lock()
	var wg sync.WaitGroup
	for _, g := range r.guests {
		wg.Add(1)
		go func() { defer wg.Done(); g.Stop() }()
	}
	r.mu.Unlock()
	r.gate.Unlock()
	wg.Wait()
	return nil
}

func runRuntime(ctx context.Context, dir string, inherited bool) error {
	syscall.Umask(0077)
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil || !filepath.IsAbs(dir) || resolved != dir || os.Geteuid() != 0 {
		return errors.New("runtime requires root and an absolute machine directory")
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 || info.Sys().(*syscall.Stat_t).Uid != 0 {
		return errors.New("runtime requires a root-owned private machine directory")
	}
	var startup *os.File
	if inherited {
		startup = os.NewFile(3, "startup")
	} else {
		startup, err = os.Open(dir)
	}
	if err != nil || startup == nil {
		return errors.New("cannot open runtime startup lock")
	}
	defer startup.Close()
	held, err := startup.Stat()
	if err != nil || !os.SameFile(info, held) || syscall.Flock(int(startup.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return errors.New("machine directory in use")
	}
	lock, err := os.OpenFile(dir+"/runtime.lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return errors.New("runtime already active")
	}
	// Recovery may terminate orphaned Firecrackers. Never do this during a
	// controller restart, only after acquiring exclusive runtime ownership.
	if err = recoverJails(dir); err != nil {
		return err
	}
	path := dir + "/runtime.sock"
	if err = remove(path); err != nil {
		return err
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	defer ln.Close()
	startup.Close()
	topo, err := hostCPUs()
	if err != nil {
		return err
	}
	if len(topo.Allowed) == 0 {
		return errors.New("empty runtime CPU set")
	}
	r := vmRuntime{cpus: topo, dir: dir, guests: map[string]*guestProcess{}, launch: microvm.Launch}
	return r.serve(ctx, ln)
}
