// Installed only inside VMAN guest images.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"vman/internal/seed"
)

func run(cmd string, args ...string) {
	c := exec.Command(cmd, args...)
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	if err := c.Run(); err != nil {
		log.Fatal(cmd, err)
	}
}
func read(p string) string { b, _ := os.ReadFile(p); return strings.TrimSpace(string(b)) }
func num(s string) uint64  { v, _ := strconv.ParseUint(s, 10, 64); return v }
func write(p, s string, mode os.FileMode) {
	if err := os.WriteFile(p, []byte(s), mode); err != nil {
		log.Fatal(err)
	}
}
func stats() (r seed.Report) {
	f := strings.Fields(strings.SplitN(read("/proc/stat"), "\n", 2)[0])
	if len(f) >= 9 {
		for _, s := range f[1:9] {
			r.CPU += num(s)
		}
		r.Busy = r.CPU - num(f[4]) - num(f[5])
	}
	for _, l := range strings.Split(read("/proc/meminfo"), "\n") {
		f = strings.Fields(l)
		if len(f) < 2 {
			continue
		}
		switch f[0] {
		case "MemTotal:":
			r.RAM = num(f[1]) * 1024
		case "MemAvailable:":
			r.RAM -= num(f[1]) * 1024
		}
	}
	var fs syscall.Statfs_t
	if syscall.Statfs("/", &fs) == nil {
		r.Disk = (fs.Blocks - fs.Bfree) * uint64(fs.Bsize)
	}
	r.RX = num(read("/sys/class/net/eth0/statistics/rx_bytes"))
	r.TX = num(read("/sys/class/net/eth0/statistics/tx_bytes"))
	f = strings.Fields(read("/sys/block/vda/stat"))
	if len(f) > 6 {
		r.Read = num(f[2]) * 512
		r.Write = num(f[6]) * 512
	}
	r.HostKey = read("/etc/ssh/ssh_host_ed25519_key.pub")
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	b, _ := exec.CommandContext(ctx, "tailscale", "status", "--json").Output()
	var st struct {
		BackendState string
		Self         struct {
			ID           string
			TailscaleIPs []string
		}
	}
	if json.Unmarshal(b, &st) == nil && st.BackendState == "Running" && len(st.Self.TailscaleIPs) > 0 {
		r.Node = st.Self.ID
		r.IP = st.Self.TailscaleIPs[0]
	}
	return
}
func main() {
	f, err := os.Open("/dev/vdb")
	if err != nil {
		log.Fatal(err)
	}
	var c seed.Config
	if json.NewDecoder(f).Decode(&c) != nil || c.ID == "" || c.Secret == "" {
		log.Fatal("invalid seed")
	}
	f.Close()
	if read("/etc/vman-id") != c.ID {
		for _, dir := range []string{"/var/lib/tailscale", "/root/.ssh", "/var/lib/cloud", "/var/log/cloud-init.log", "/var/log/cloud-init-output.log", "/etc/vman-init", "/etc/ssh/vman_keys"} {
			if err := os.RemoveAll(dir); err != nil {
				log.Fatal(err)
			}
		}
		keys, _ := filepath.Glob("/etc/ssh/ssh_host_*")
		for _, k := range keys {
			if err := os.Remove(k); err != nil {
				log.Fatal(err)
			}
		}
		run("ssh-keygen", "-A")
		if err := os.MkdirAll("/root/.ssh", 0700); err != nil {
			log.Fatal(err)
		}
		write("/etc/machine-id", seed.MachineID(c.ID)+"\n", 0644)
		write("/etc/hostname", c.Name+"\n", 0644)
		write("/etc/vman-id", c.ID, 0600)
	}
	if err := syscall.Sethostname([]byte(c.Name)); err != nil {
		log.Fatal(err)
	}
	if c.DetachTailnet {
		if err := os.RemoveAll("/var/lib/tailscale"); err != nil {
			log.Fatal(err)
		}
	}
	if err := installKeys(c.Keys); err != nil {
		log.Fatal(err)
	}
	filesystem := "ready"
	if exec.Command("resize2fs", "/dev/vda").Run() != nil {
		filesystem = "failed"
	}
	run("ip", "link", "set", "eth0", "up")
	run("ip", "addr", "replace", "192.0.2.2/30", "dev", "eth0")
	run("ip", "route", "replace", "default", "via", "192.0.2.1")
	os.Remove("/etc/resolv.conf")
	write("/etc/resolv.conf", "nameserver 1.1.1.1\nnameserver 8.8.8.8\n", 0644)
	run("systemd-notify", "--ready")
	go provision(c)
	if exec.Command("systemctl", "--no-block", "start", "ssh.service").Run() != nil {
		log.Print("SSH service unavailable")
	}
	if !c.DetachTailnet {
		if exec.Command("systemctl", "--no-block", "start", "tailscaled.service").Run() != nil {
			log.Print("Tailscale service unavailable")
		}
	}
	go func() {
		if c.AuthKey == "" {
			return
		}
		for i := 0; i < 60; i++ {
			if _, e := os.Stat("/run/tailscale/tailscaled.sock"); e == nil {
				break
			}
			time.Sleep(time.Second)
		}
		if c.AuthKey != "" {
			write("/run/vman-auth", c.AuthKey, 0600)
			defer os.Remove("/run/vman-auth")
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()
			if exec.CommandContext(ctx, "tailscale", "up", "--auth-key=file:/run/vman-auth", "--hostname="+c.Name, "--accept-dns=false").Run() != nil {
				log.Print("Tailscale enrollment failed")
			}
		}
	}()
	srv := http.Server{Addr: "192.0.2.2:9988", ReadTimeout: 4 * time.Second, WriteTimeout: 5 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+c.Secret {
			http.Error(w, "denied", http.StatusForbidden)
			return
		}
		if r.Method == "POST" && r.URL.Path == "/stop" {
			fmt.Fprintln(w, "ok")
			go run("systemctl", "reboot")
			return
		}
		switch r.URL.Path {
		case "/keys":
			var keys []string
			if r.Method != "POST" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&keys) != nil || installKeys(keys) != nil {
				http.Error(w, "key update failed", http.StatusBadRequest)
				return
			}
			fmt.Fprint(w, seed.Revision(keys))
		case "/terminal":
			terminal(w, r)
		default:
			report := stats()
			report.Version = 2
			report.Filesystem = filesystem
			report.Init = read("/etc/vman-init")
			report.KeyRevision = read("/run/vman-revision")
			json.NewEncoder(w).Encode(report)
		}
	})}
	log.Fatal(srv.ListenAndServe())
}
