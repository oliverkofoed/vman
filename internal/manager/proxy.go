package manager

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"vman/internal/microvm"
	"vman/internal/providers"
)

type object = map[string]any

func (t Target) key() string { return fmt.Sprintf("%s:%d", t.VM, t.Port) }

type connectors struct {
	running map[string]context.CancelFunc
	wg      sync.WaitGroup
}

type proxy struct {
	manager         *Manager
	account, domain string
	counter         sync.Map
}

func (p *proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	host := strings.ToLower(r.Host)
	if h, _, e := net.SplitHostPort(host); e == nil {
		host = h
	}
	if host != p.domain && !strings.HasSuffix(host, "."+p.domain) {
		http.NotFound(w, r)
		return
	}
	clean := path.Clean(r.URL.Path)
	if clean != r.URL.Path && clean+"/" != r.URL.Path || strings.ContainsAny(r.URL.Path, "\\\x00") || r.URL.RawPath != "" {
		http.Error(w, "invalid path", http.StatusBadRequest)
		return
	}
	s := p.manager
	s.Lock()
	var selected Route
	for _, route := range s.Routes {
		if route.Account != p.account || route.Host != host || len(route.Path) <= len(selected.Path) {
			continue
		}
		if route.Path == "/" || clean == route.Path || strings.HasPrefix(clean, route.Path+"/") {
			selected = route
		}
	}
	type dest struct {
		m    microvm.Instance
		port int
	}
	var choices []dest
	for _, target := range selected.Targets {
		v := s.find(target.VM)
		if v != nil && v.Account == p.account && v.Phase == "running" && s.live.running[v.ID] != nil {
			choices = append(choices, dest{s.live.running[v.ID], target.Port})
		}
	}
	s.Unlock()
	if selected.ID == "" {
		http.NotFound(w, r)
		return
	}
	if len(choices) == 0 {
		http.Error(w, "no healthy targets", http.StatusServiceUnavailable)
		return
	}
	val, _ := p.counter.LoadOrStore(selected.ID, new(atomic.Uint64))
	start := val.(*atomic.Uint64).Add(1) - 1
	tr := &http.Transport{DisableKeepAlives: true, ResponseHeaderTimeout: 30 * time.Second, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		for i := range choices {
			d := choices[(int(start)+i)%len(choices)]
			short, cancel := context.WithTimeout(ctx, 2*time.Second)
			c, err := d.m.Dial(short, d.port)
			cancel()
			if err == nil {
				return c, nil
			}
		}
		return nil, errors.New("no healthy targets")
	}}
	rp := httputil.ReverseProxy{Transport: tr, Rewrite: func(pr *httputil.ProxyRequest) {
		pr.SetURL(&url.URL{Scheme: "http", Host: "guest"})
		pr.Out.Host = host
		pr.Out.Header.Set("X-Forwarded-Proto", "https")
		pr.Out.Header.Set("X-Forwarded-Host", host)
	}, ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
		http.Error(w, "no healthy targets", http.StatusServiceUnavailable)
	}}
	rp.ServeHTTP(w, r)
}

func (s *Manager) supervise(ctx context.Context) {
	c := &connectors{running: map[string]context.CancelFunc{}}
	defer c.wg.Wait()
	timer := time.NewTicker(2 * time.Second)
	defer timer.Stop()
	for {
		s.Lock()
		keep := map[string]bool{}
		for id, p := range s.live.Profiles {
			for name, z := range p.Zones {
				if len(z.Records) == 0 {
					continue
				}
				keep[z.Tunnel] = true
				if _, ok := c.running[z.Tunnel]; ok {
					continue
				}
				child, cancel := context.WithCancel(ctx)
				c.running[z.Tunnel] = cancel
				c.wg.Add(1)
				go func() {
					defer c.wg.Done()
					for child.Err() == nil {
						if err := s.connector(child, id, name, z); err != nil && child.Err() == nil {
							log.Printf("connector for %s stopped: %v", name, err)
						}
						select {
						case <-child.Done():
							return
						case <-time.After(5 * time.Second):
						}
					}
				}()
			}
		}
		for id, cancel := range c.running {
			if !keep[id] {
				cancel()
				delete(c.running, id)
			}
		}
		s.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
	}
}

func (s *Manager) connector(ctx context.Context, account, name string, z providers.Zone) error {
	dir := s.live.dir + "/tunnels/" + z.Tunnel
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	// Keep the directory root-owned and non-writable by the connector. The
	// connector only sees its own socket and credential file through its cwd.
	if err := os.Chown(dir, 0, z.UID); err != nil {
		return err
	}
	if err := os.Chmod(dir, 0750); err != nil {
		return err
	}
	if err := remove(dir + "/proxy.sock"); err != nil {
		return err
	}
	ln, err := net.Listen("unix", dir+"/proxy.sock")
	if err != nil {
		return err
	}
	defer ln.Close()
	if err = os.Chown(dir+"/proxy.sock", z.UID, z.UID); err != nil {
		return err
	}
	if err = os.Chmod(dir+"/proxy.sock", 0600); err != nil {
		return err
	}
	for file, v := range map[string]object{
		"config.yml":       {"tunnel": z.Tunnel, "credentials-file": "/proc/self/fd/4/credentials.json", "ingress": []object{{"service": "unix:/proc/self/fd/4/proxy.sock"}}},
		"credentials.json": {"AccountTag": z.Account, "TunnelID": z.Tunnel, "TunnelSecret": z.Secret},
	} {
		b, _ := json.Marshal(v)
		p := dir + "/" + file
		if err = os.WriteFile(p, b, 0600); err != nil {
			return err
		}
		if err = os.Chown(p, 0, z.UID); err != nil {
			return err
		}
		if err = os.Chmod(p, 0640); err != nil {
			return err
		}
		defer remove(p)
	}
	srv := http.Server{Handler: &proxy{manager: s, account: account, domain: name}, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second}
	go srv.Serve(ln)
	defer srv.Close()
	return connectorExec(ctx, s.live.dir+"/bin/cloudflared", dir, z.UID, "tunnel", "--no-autoupdate", "--config", "/proc/self/fd/4/config.yml", "run", z.Tunnel)
}

func connectorExec(ctx context.Context, binary, dir string, uid int, args ...string) error {
	// Do not open the machine directory to connector UIDs. Give this process
	// descriptor capabilities for its binary and its own tunnel directory.
	exe, e := os.Open(binary)
	if e != nil {
		return e
	}
	defer exe.Close()
	scope, e := os.Open(dir)
	if e != nil {
		return e
	}
	defer scope.Close()
	cmd := exec.CommandContext(ctx, "/proc/self/fd/3", args...)
	cmd.ExtraFiles = []*os.File{exe, scope}
	cmd.Dir = "/"
	cmd.Env = []string{"HOME=/proc/self/fd/4", "TMPDIR=/proc/self/fd/4"}
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uint32(uid), Gid: uint32(uid)}}
	return cmd.Run()
}
