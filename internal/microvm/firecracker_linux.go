package microvm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sync"
	"syscall"
	"time"
	"vman/internal/seed"
)

type machine struct {
	cmd    *exec.Cmd
	net    *network
	done   chan struct{}
	secret string
	once   sync.Once
}

func (m *machine) Done() <-chan struct{} { return m.done }
func (m *machine) Dial(ctx context.Context, port int) (net.Conn, error) {
	if port < 1 || port > 65535 || port == 9988 {
		return nil, errors.New("reserved or invalid port")
	}
	return m.net.dial(ctx, port)
}
func (m *machine) Service(ctx context.Context) (net.Conn, string, error) {
	c, e := m.net.dial(ctx, 9988)
	return c, m.secret, e
}
func (m *machine) guest(method, path string) (seed.Report, error) {
	var r seed.Report
	c := http.Client{Timeout: 4 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, Transport: &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) { return m.net.dial(ctx, 9988) }}}
	req, _ := http.NewRequest(method, "http://guest/"+path, nil)
	req.Header.Set("Authorization", "Bearer "+m.secret)
	res, e := c.Do(req)
	if e != nil {
		return r, e
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return r, errors.New("guest unavailable")
	}
	if method == "GET" {
		e = json.NewDecoder(io.LimitReader(res.Body, 16384)).Decode(&r)
	}
	return r, e
}
func (m *machine) Report() (seed.Report, error) { return m.guest("GET", "status") }
func (m *machine) Stop() error {
	m.once.Do(func() {
		select {
		case <-m.done:
			return
		default:
		}
		if _, err := m.guest("POST", "stop"); err == nil {
			select {
			case <-m.done:
				return
			case <-time.After(20 * time.Second):
			}
		}
		m.cmd.Process.Kill()
		<-m.done
	})
	return nil
}
func Launch(b Boot) (Instance, error) {
	if !regexp.MustCompile("^vm-[a-z0-9]+$").MatchString(b.Seed.ID) || b.UID < 100000 || b.Seed.Secret == "" {
		return nil, errors.New("invalid VM identity")
	}
	ns, fd, e := tap(b.UID)
	if e != nil {
		return nil, e
	}
	defer ns.Close()
	netw, e := gateway(fd, b.Resolve)
	if e != nil {
		return nil, e
	}
	jail := filepath.Join(b.Base, "jails", "firecracker", b.Seed.ID)
	root := filepath.Join(jail, "root")
	started := false
	defer func() {
		if !started {
			netw.close()
		}
	}()
	if e = os.MkdirAll(filepath.Dir(jail), 0700); e != nil {
		return nil, e
	}
	if e = os.Mkdir(jail, 0700); e != nil {
		return nil, e
	}
	defer func() {
		if !started {
			os.RemoveAll(jail)
		}
	}()
	if e = os.Mkdir(root, 0755); e != nil {
		return nil, e
	}
	if e = os.Link(b.Disk, root+"/disk"); e != nil {
		return nil, e
	}
	if e = os.Chown(root+"/disk", b.UID, b.UID); e != nil {
		return nil, e
	}
	if e = os.Link(b.Base+"/bin/vmlinux", root+"/kernel"); e != nil {
		return nil, e
	}
	if b.Seed.UserData != "" {
		f, err := os.OpenFile(root+"/cidata", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0400)
		if err != nil {
			return nil, err
		}
		err = b.Seed.WriteNoCloud(f)
		closeErr := f.Close()
		if err != nil {
			return nil, err
		}
		if closeErr != nil {
			return nil, closeErr
		}
		if err = os.Chown(root+"/cidata", b.UID, b.UID); err != nil {
			return nil, err
		}
		b.Seed.NoCloud = true
		b.Seed.UserData = ""
	}
	data, e := json.Marshal(b.Seed)
	if e != nil {
		return nil, e
	}
	data = append(data, make([]byte, 512-len(data)%512)...)
	if e = os.WriteFile(root+"/seed", data, 0400); e != nil {
		return nil, e
	}
	if e = os.Chown(root+"/seed", b.UID, b.UID); e != nil {
		return nil, e
	}
	type M = map[string]any
	cfg := M{
		"boot-source":        M{"kernel_image_path": "/kernel", "boot_args": "console=ttyS0 reboot=k panic=1 pci=off rw net.ifnames=0 random.trust_cpu=on systemd.machine_id=" + seed.MachineID(b.Seed.ID)},
		"machine-config":     M{"vcpu_count": b.CPU, "mem_size_mib": 1024 * b.RAM},
		"drives":             []M{{"drive_id": "root", "path_on_host": "/disk", "is_root_device": true, "is_read_only": false}, {"drive_id": "seed", "path_on_host": "/seed", "is_root_device": false, "is_read_only": true}},
		"network-interfaces": []M{{"iface_id": "eth0", "host_dev_name": "tap0", "guest_mac": "02:00:00:00:00:02"}},
		"entropy":            M{},
	}
	if b.Seed.NoCloud {
		cfg["drives"] = append(cfg["drives"].([]M), M{"drive_id": "cidata", "path_on_host": "/cidata", "is_root_device": false, "is_read_only": true})
	}
	data, e = json.Marshal(cfg)
	if e != nil {
		return nil, e
	}
	if e = os.WriteFile(root+"/config.json", data, 0644); e != nil {
		return nil, e
	}
	if e = os.Chmod(root+"/config.json", 0644); e != nil {
		return nil, e
	}
	uid := fmt.Sprint(b.UID)
	cmd := exec.Command(b.Base+"/bin/jailer", "--id", b.Seed.ID, "--exec-file", b.Base+"/bin/firecracker", "--chroot-base-dir", b.Base+"/jails", "--netns", fmt.Sprintf("/proc/%d/fd/%d", os.Getpid(), ns.Fd()), "--uid", uid, "--gid", uid, "--resource-limit", "no-file=256", "--", "--no-api", "--config-file", "/config.json")
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	cmd.Dir = b.Base
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	f, e := os.OpenFile(b.Base+"/"+b.Seed.ID+".log", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	if e != nil {
		return nil, e
	}
	log := &limited{w: f, left: 2 << 20}
	cmd.Stdout = log
	cmd.Stderr = log
	if e = startOnCPUs(cmd, b.CPUs); e != nil {
		f.Close()
		return nil, e
	}
	started = true
	m := &machine{cmd: cmd, net: netw, secret: b.Seed.Secret, done: make(chan struct{})}
	go func() { cmd.Wait(); f.Close(); netw.close(); os.RemoveAll(jail); close(m.done) }()
	select {
	case <-m.done:
		return nil, errors.New("Firecracker exited during startup, inspect the VM log")
	case <-time.After(300 * time.Millisecond):
		if len(b.CPUs) > 0 {
			if err := m.affinity(b.CPUs, b.Pins, b.CPU); err != nil {
				cmd.Process.Kill()
				<-m.done
				return nil, err
			}
		}
		return m, nil
	}
}

type limited struct {
	w    io.Writer
	left int
}

func (l *limited) Write(p []byte) (int, error) {
	if l.left > 0 {
		n, _ := l.w.Write(p[:min(len(p), l.left)])
		l.left -= n
	}
	return len(p), nil
}
