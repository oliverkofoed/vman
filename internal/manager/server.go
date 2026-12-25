package manager

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"slices"
	"syscall"
	"time"

	"vman/internal/server"
)

func start(mode, dir, email string, dashboard server.Config, external bool, bootArgs []string) error {
	cap, problem := inspect(dir)
	if err := dashboard.Validate(); err != nil {
		return err
	}
	if mode == "doctor" {
		build := processBuild()
		fmt.Printf("VMAN %s (revision %.12s)\n", build.Version, build.Revision)
		fmt.Printf("Storage %s\nCapacity %d CPUs, %d GiB RAM, %d GiB disk\n", dir, cap.CPU, cap.RAM, cap.Disk)
		if dashboard.Socket != "" {
			fmt.Printf("SSH socket %s (127.0.0.1:%d)\n", dashboard.Socket, dashboard.ForwardPort())
		}
		if dashboard.HTTPS() {
			host, ip, err := dashboard.HTTPSAddress(context.Background())
			if err != nil {
				return err
			}
			if dashboard.Direct.Enabled() {
				fmt.Println("Direct HTTPS", host, ip)
			} else {
				fmt.Println("Tailscale", host, ip)
			}
		}
		if problem != "" {
			return errors.New(problem)
		}
		return nil
	}
	// Fail early on a misconfigured manual HTTPS-only launch. During boot
	// or with SSH available, allow HTTPS to come online independently.
	if !external && dashboard.Socket == "" {
		if _, _, err := dashboard.HTTPSAddress(context.Background()); err != nil {
			return err
		}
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
	e = dashboard.Serve(ctx, s.dashboard(), external)
	cancel()
	<-done
	<-tunnels
	return e
}
