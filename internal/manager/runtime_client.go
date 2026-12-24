package manager

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"

	"vman/internal/seed"
)

type runtimeClient struct{ path, session string }
type runtimeGuest struct {
	client *runtimeClient
	id     string
	done   chan struct{}
	once   sync.Once
}

type streamConn struct {
	net.Conn
	reader *bufio.Reader
}

func (s *streamConn) Read(p []byte) (int, error) { return s.reader.Read(p) }
func (s *streamConn) CloseWrite() error          { return s.Conn.(*net.UnixConn).CloseWrite() }

func (r *runtimeClient) call(ctx context.Context, q runtimeRequest) (runtimeReply, net.Conn, error) {
	var res runtimeReply
	q.Session = r.session
	deadline := time.Now().Add(40 * time.Second)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	dial := net.Dialer{Deadline: deadline}
	c, e := dial.DialContext(ctx, "unix", r.path)
	if e != nil {
		return res, nil, e
	}
	defer func() {
		if c != nil {
			c.Close()
		}
	}()
	c.SetDeadline(deadline)
	if e = json.NewEncoder(c).Encode(q); e != nil {
		return res, nil, e
	}
	reader := bufio.NewReader(c)
	b, e := reader.ReadBytes('\n')
	if e != nil {
		return res, nil, e
	}
	if e = json.Unmarshal(b, &res); e != nil {
		return res, nil, e
	}
	if res.Error != "" {
		return res, nil, errors.New(res.Error)
	}
	if (q.Op == "service" || q.Op == "dial") && !res.Missing {
		c.SetDeadline(time.Time{})
		stream := &streamConn{c, reader}
		c = nil
		return res, stream, nil
	}
	return res, nil, nil
}

func (g *runtimeGuest) request(ctx context.Context, op string, port int) (runtimeReply, net.Conn, error) {
	res, c, e := g.client.call(ctx, runtimeRequest{ID: g.id, Op: op, Port: port})
	if res.Missing {
		g.once.Do(func() { close(g.done) })
		if op != "stop" {
			e = errors.New("guest exited")
		}
	}
	return res, c, e
}

func (g *runtimeGuest) Done() <-chan struct{} { return g.done }
func (g *runtimeGuest) Stop() error {
	_, _, e := g.request(context.Background(), "stop", 0)
	if e == nil {
		g.once.Do(func() { close(g.done) })
	}
	return e
}

func (g *runtimeGuest) Report() (seed.Report, error) {
	res, _, e := g.request(context.Background(), "report", 0)
	return res.Report, e
}

func (g *runtimeGuest) Dial(ctx context.Context, port int) (net.Conn, error) {
	_, c, e := g.request(ctx, "dial", port)
	return c, e
}

func (g *runtimeGuest) UDP(int) (net.Conn, error) {
	return nil, errors.New("UDP is handled inside the runtime")
}

func (r *runtimeClient) guest(id string) *runtimeGuest {
	return &runtimeGuest{client: r, id: id, done: make(chan struct{})}
}

func (s *Manager) attachRuntime(external bool) error {
	l := s.live
	r := &runtimeClient{path: l.dir + "/runtime.sock"}
	attach := func() (runtimeReply, error) {
		res, _, e := r.call(context.Background(), runtimeRequest{Op: "attach-v1"})
		return res, e
	}
	res, err := attach()
	if !external && (errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, os.ErrNotExist)) {
		exe, e := os.Executable()
		if e != nil {
			return e
		}
		logFile, e := os.OpenFile(l.dir+"/runtime.log", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if e != nil {
			return e
		}
		defer logFile.Close()
		cmd := exec.Command(exe, "runtime", "--dir", l.dir, "--inherited-lock")
		cmd.ExtraFiles = []*os.File{l.lock}
		cmd.Stderr, cmd.Stdout = logFile, logFile
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		if e = cmd.Start(); e != nil {
			return e
		}
		exit := make(chan error, 1)
		go func() { exit <- cmd.Wait() }()
		for i := 0; i < 200 && err != nil; i++ {
			select {
			case <-exit:
				return errors.New("runtime failed to start, see runtime.log")
			case <-time.After(50 * time.Millisecond):
				res, err = attach()
			}
		}
	}
	if err != nil {
		return fmt.Errorf("attach to VM runtime: %w", err)
	}
	if res.Session == "" {
		return errors.New("runtime protocol mismatch")
	}
	if res.CPUs == nil {
		return errors.New("CPU scheduling requires a runtime upgrade. Stop all guests before restarting the runtime")
	}
	l.cpus = *res.CPUs
	if len(l.cpus.Allowed) > 0 {
		l.capacity.CPU = min(l.capacity.CPU, len(l.cpus.Allowed))
	}
	l.exits = map[string]bool{}
	for _, id := range res.Exits {
		l.exits[id] = true
	}
	r.session = res.Session
	for _, active := range res.Running {
		v := s.find(active.ID)
		p := l.Plans[active.ID]
		if v == nil || p == nil || !p.Provisioned || active != spec(*v, p) || v.Phase == "stopped" || v.Phase == "failed" {
			return fmt.Errorf("runtime and inventory disagree for %s", active.ID)
		}
		l.running[active.ID] = r.guest(active.ID)
	}
	l.remote = r
	l.runtimeBuild = res.Build
	l.lastHeartbeat = time.Now()
	return nil
}

func (g *runtimeGuest) Service(ctx context.Context) (net.Conn, string, error) {
	res, c, e := g.request(ctx, "service", 0)
	return c, res.Secret, e
}
