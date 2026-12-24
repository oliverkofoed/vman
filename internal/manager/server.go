package manager

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"syscall"
	"time"

	"vman/internal/server"
)

func start(mode, dir, email string, port int, socket, accounts string, direct server.Direct, external bool, bootArgs []string) error {
	cap, problem := inspect(dir)
	var host, ip string
	var e error
	if direct.Enabled() {
		if socket != "" || accounts != "" || port < 1 || port > 65535 {
			return errors.New("invalid direct HTTPS settings")
		}
		if mode == "doctor" || !external {
			if err := direct.Validate(); err != nil {
				return err
			}
		}
		host, ip = direct.Host, direct.IP
	} else if socket == "" {
		if accounts != "" {
			return errors.New("--ssh-accounts requires --ssh-socket")
		}
		if mode == "doctor" || !external {
			host, ip, e = server.Self()
		}
	} else if port < 1 || port > 65535 {
		return errors.New("choose a valid local forward port")
	}
	if mode == "doctor" {
		build := processBuild()
		fmt.Printf("VMAN %s (revision %.12s)\n", build.Version, build.Revision)
		fmt.Printf("Storage %s\nCapacity %d CPUs, %d GiB RAM, %d GiB disk\n", dir, cap.CPU, cap.RAM, cap.Disk)
		if direct.Enabled() {
			fmt.Println("Direct HTTPS", host, ip)
		} else if socket == "" {
			fmt.Println("Tailscale", host, ip)
		} else {
			fmt.Println("SSH socket", socket)
		}
		if problem != "" {
			return errors.New(problem)
		}
		return e
	}
	if e != nil {
		return e
	}
	if os.Geteuid() != 0 {
		return errors.New("serve requires root for jailer and private networks")
	}
	syscall.Umask(0077)
	_, storeErr := os.Stat(dir + "/vman.db")
	if cap.RAM < 1 || (cap.Disk < 4 && storeErr != nil) {
		return errors.New("insufficient machine capacity")
	}
	if external {
		// During system boot wait for the runtime to release its startup lock.
		c, err := net.DialTimeout("unix", dir+"/runtime.sock", time.Second)
		if err != nil {
			return fmt.Errorf("waiting for VM runtime: %w", err)
		}
		c.Close()
	}
	s, e := openStore(dir, email, cap)
	if e != nil {
		return e
	}
	defer s.live.close()
	defer s.stopTerminals()
	s.live.startup = hostStartup(dir, bootArgs)
	if e = installBundle(dir); e != nil {
		return e
	}
	if problem == "" {
		for _, name := range []string{"firecracker", "jailer", "vmlinux"} {
			if _, e = os.Stat(dir + "/bin/" + name); e != nil {
				problem = "missing runtime helper " + name
			}
		}
	}
	s.live.unavailable = problem
	if problem != "" {
		if external {
			return errors.New(problem)
		}
		log.Print("VM launch disabled: ", problem)
	}
	s.live.address = ip
	if !slices.ContainsFunc(s.Images, func(m Image) bool { return m.Source == "Catalog" }) {
		log.Print("No catalog installed. Add catalog/images.json or import a VMAN guest image.")
	}
	if e = s.attachRuntime(external); e != nil {
		return e
	}
	if err := s.restorePins(); err != nil {
		return err
	}
	if err := s.checkCapacity(s.Accounts, s.VMs, s.Reserve, s.Factor, false); err != nil {
		return fmt.Errorf("saved allocations exceed host capacity: %w", err)
	}
	srv := &http.Server{ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32768}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	done := make(chan struct{})
	go func() { defer close(done); s.run(ctx) }()
	tunnels := make(chan struct{})
	go func() { defer close(tunnels); s.supervise(ctx) }()
	go func() {
		tick := time.NewTicker(5 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				srv.Close()
				return
			case <-tick.C:
				if _, _, err := s.live.remote.call(ctx, runtimeRequest{Op: "ping"}); err != nil {
					if ctx.Err() == nil {
						log.Printf("runtime disconnected: %v", err)
					}
					cancel()
					continue
				}
				s.Lock()
				s.live.lastHeartbeat = time.Now()
				s.Unlock()
			}
		}
	}()
	// Guest recovery under systemd must not wait on a certificate, a
	// dashboard IP address, or a separately managed Tailscale daemon.
	listen := func() (net.Listener, error) {
		if external && direct.Enabled() {
			if err := direct.Validate(); err != nil {
				return nil, err
			}
		} else if external && socket == "" {
			host, ip, e = server.Self()
			if e != nil {
				return nil, e
			}
			s.Lock()
			s.live.address = ip
			s.Unlock()
		}
		var ln net.Listener
		if socket != "" {
			ln, e = server.ListenSSH(socket, accounts, port, srv, s.dashboard())
			if e == nil {
				log.Printf("VMAN SSH dashboard via %s, forward to 127.0.0.1:%d", socket, port)
			}
		} else {
			site := net.JoinHostPort(host, strconv.Itoa(port))
			if port == 443 {
				site = host
			}
			if direct.Enabled() {
				ln, e = direct.Listen(s.dashboard(), srv, site, net.JoinHostPort(ip, strconv.Itoa(port)))
			} else {
				srv.Handler = s.dashboard().Handler("https", site, server.Whois, false)
				srv.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS13, GetCertificate: func(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
					if hello.ServerName != host {
						return nil, errors.New("expected Tailscale DNS name")
					}
					data, e := server.LocalGet(hello.Context(), "cert/"+host+"?type=pair")
					if e != nil {
						return nil, e
					}
					cert, e := tls.X509KeyPair(data, data)
					return &cert, e
				}}
				ln, e = net.Listen("tcp4", net.JoinHostPort(ip, strconv.Itoa(port)))
			}
			if e == nil {
				log.Print("VMAN https://" + site)
			}
		}
		return ln, e
	}
	for ctx.Err() == nil {
		ln, err := listen()
		if err != nil {
			e = err
			if !external {
				break
			}
			log.Printf("dashboard not ready, retrying in 5s: %v", err)
			select {
			case <-ctx.Done():
			case <-time.After(5 * time.Second):
			}
			continue
		}
		if socket != "" {
			e = srv.Serve(ln)
		} else {
			e = srv.ServeTLS(ln, "", "")
		}
		ln.Close()
		break
	}
	cancel()
	<-done
	<-tunnels
	if e == http.ErrServerClosed {
		return nil
	}
	return e
}
