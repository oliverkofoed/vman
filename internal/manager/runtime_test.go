package manager

import (
	"context"
	"net"
	"runtime"
	"sync"
	"testing"
	"time"

	"vman/internal/microvm"
	"vman/internal/seed"
)

type fakeGuest struct {
	microvm.Instance
	done chan struct{}
	once sync.Once
}

func (g *fakeGuest) Done() <-chan struct{} { return g.done }
func (g *fakeGuest) Stop() error           { g.once.Do(func() { close(g.done) }); return nil }

func TestRuntimeReconnect(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Setenv("TMPDIR", "/private/tmp")
	}
	s := testManager(t)
	v := VM{ID: "vm-abc", Account: liveOwner, Name: "test", Started: 123, Resources: Resources{1, 1, 4}, Runtime: Runtime{CPUMode: sharedCPU, Phase: "running", PrivateIP: "10.77.0.1"}}
	s.VMs = []VM{v}
	p := &plan{UID: 200123, Provisioned: true}
	s.live.Plans[v.ID] = p
	g := &fakeGuest{done: make(chan struct{})}
	r := &vmRuntime{cpus: virtualTopology(8), guests: map[string]*guestProcess{}, launch: func(b microvm.Boot) (microvm.Instance, error) { return g, nil }}
	ln, e := net.Listen("unix", s.live.dir+"/runtime.sock")
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- r.serve(ctx, ln) }()
	defer func() {
		cancel()
		if e := <-done; e != nil {
			t.Error(e)
		}
	}()
	if e = s.attachRuntime(true); e != nil {
		t.Fatal(e)
	}
	if s.live.runtimeBuild == nil || *s.live.runtimeBuild != processBuild() || s.live.lastHeartbeat.IsZero() {
		t.Fatal("missing runtime build or heartbeat on attachment")
	}
	old := s.live.remote
	q := runtimeRequest{Op: "boot", Spec: spec(v, p), Seed: seed.Config{ID: v.ID}}
	if _, _, e = old.call(ctx, q); e != nil {
		t.Fatal(e)
	}
	if e = s.attachRuntime(true); e != nil {
		t.Fatal(e)
	}
	if s.live.running[v.ID] == nil {
		t.Fatal("did not reconnect")
	}
	if old.guest(v.ID).Stop() == nil {
		t.Fatal("old session can still stop VMs")
	}
	if _, m := r.resolve("foreign")("test.vman"); m != nil {
		t.Fatal("cross-account DNS")
	}
	if ip, m := r.resolve(liveOwner)("test.vman"); ip.String() != v.PrivateIP || m != g {
		t.Fatal("lost DNS")
	}
	p.UID++
	if e = s.attachRuntime(true); e == nil {
		t.Fatal("mismatched identity accepted")
	}
	select {
	case <-g.done:
		t.Fatal("running guest was killed")
	default:
	}
}

func TestRuntimeExpiry(t *testing.T) {
	g := &fakeGuest{done: make(chan struct{})}
	r := &vmRuntime{cpus: virtualTopology(8), guests: map[string]*guestProcess{}, launch: func(b microvm.Boot) (microvm.Instance, error) { return g, nil }}
	s := machineSpec{CPU: 1, Mode: sharedCPU, ID: "vm-123", Name: "short", Account: liveOwner, PrivateIP: "10.77.0.2", Expires: time.Now().Unix() + 1}
	if err := r.boot(runtimeRequest{Spec: s, Seed: seed.Config{ID: s.ID}}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-g.done:
	case <-time.After(3 * time.Second):
		t.Fatal("runtime ignored TTL without controller")
	}
}
