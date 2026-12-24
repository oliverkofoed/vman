//go:build linux

package manager

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/sys/unix"

	"vman/internal/metrics"
)

// Uses a disposable machine directory with the Debian catalog and an absolute
// path to a built VMAN. No public listener or real account credentials.
func TestRuntimeKVM(t *testing.T) {
	dir, exe := os.Getenv("VMAN_RESTART_TEST"), os.Getenv("VMAN_TEST_BINARY")
	if dir == "" || exe == "" {
		t.Skip("requires disposable VMAN_RESTART_TEST and VMAN_TEST_BINARY")
	}
	if _, err := os.Stat(dir + "/vman.db"); !os.IsNotExist(err) {
		t.Fatal("requires a fresh machine directory")
	}
	start := func(args ...string) *exec.Cmd {
		c := exec.Command(exe, args...)
		c.Stderr = os.Stderr
		if e := c.Start(); e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() {
			if c.ProcessState == nil {
				c.Process.Signal(syscall.SIGTERM)
				c.Wait()
			}
		})
		return c
	}
	runtime := func() *exec.Cmd {
		c := start("runtime", "--dir", dir)
		for i := 0; i < 100; i++ {
			if conn, e := net.Dial("unix", dir+"/runtime.sock"); e == nil {
				conn.Close()
				return c
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatal("runtime did not start")
		return nil
	}
	proc := runtime()
	sock := filepath.Join(dir, "dashboard.sock")
	api := http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", sock)
	}}}
	type liveState struct {
		State
		DiskPressure string `json:"diskPressure"`
		Hardware     [3]int `json:"hardware"`
	}
	var latest liveState
	status := func() (v VM, ok bool) {
		req, _ := http.NewRequest("GET", "http://127.0.0.1:8443/v1/state", nil)
		req.Header.Set("X-VMAN", "1")
		res, e := api.Do(req)
		if e != nil {
			return
		}
		defer res.Body.Close()
		latest = liveState{}
		if res.StatusCode != 200 || json.NewDecoder(res.Body).Decode(&latest) != nil {
			return
		}
		if len(latest.VMs) > 0 {
			v = latest.VMs[0]
		}
		return v, true
	}
	controller := func() *exec.Cmd {
		c := start("serve", "--external-runtime", "--dir", dir, "--owner", testOwner, "--ssh-socket", sock, "--ssh-accounts", "root="+testOwner)
		for i := 0; i < 100; i++ {
			if _, ok := status(); ok {
				return c
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatal("controller did not start")
		return nil
	}
	stop := func(c *exec.Cmd) {
		if e := c.Process.Signal(syscall.SIGTERM); e != nil {
			t.Fatal(e)
		}
		if e := c.Wait(); e != nil {
			t.Fatal(e)
		}
	}
	action := func(q Action) {
		b, _ := json.Marshal(q)
		req, _ := http.NewRequest("POST", "http://127.0.0.1:8443/v1/action", strings.NewReader(string(b)))
		req.Header.Set("X-VMAN", "1")
		req.Header.Set("Content-Type", "application/json")
		res, e := api.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer res.Body.Close()
		if res.StatusCode != 200 {
			var data any
			json.NewDecoder(res.Body).Decode(&data)
			t.Fatalf("action %s %d %v", q.Op, res.StatusCode, data)
		}
	}
	wait := func(phase string) VM {
		for i := 0; i < 75; i++ {
			if v, ok := status(); ok {
				if v.Phase == phase {
					return v
				}
				if v.Phase == "failed" {
					t.Fatal(v.Problem)
				}
			}
			time.Sleep(time.Second)
		}
		t.Fatalf("did not become %s", phase)
		return VM{}
	}
	_, key, _ := ed25519.GenerateKey(nil)
	signer, _ := ssh.NewSignerFromKey(key)
	manager := controller()
	if img := os.Getenv("VMAN_TEST_FEATURES"); img != "" {
		exerciseGuest(t, dir, sock, api, img, signer, action, wait, status, func() { stop(manager) }, func() { manager = controller() })
		return
	}
	create := func(name, mode string, n int) VM {
		action(Action{Op: "create", Name: name, CPUMode: mode, Image: "debian-stable", SSHPublicKey: string(ssh.MarshalAuthorizedKey(signer.PublicKey())), Resources: Resources{n, 1, 4}, TTL: "10m"})
		return wait("running")
	}
	cpuTest := os.Getenv("VMAN_TEST_CPU") == "1"
	var v VM
	if cpuTest {
		shared := create("shared-test", sharedCPU, 1)
		reserved := create("reserved-test", reservedCPU, 2)
		v = create("restart-test", dedicatedCPU, 2)
		checkPlacement(t, dir, shared, reserved, v)
		action(Action{Op: "delete", ID: reserved.ID})
		action(Action{Op: "delete", ID: shared.ID})
		for _, guest := range []VM{shared, reserved} {
			for i := 0; i < 45; i++ {
				if _, err := os.Stat(dir + "/disks/" + guest.ID + ".ext4"); os.IsNotExist(err) {
					break
				}
				time.Sleep(time.Second)
			}
		}
	} else {
		v = create("restart-test", "", 1)
	}
	var probe metrics.Probe
	probe.Read(dir, []string{v.ID})
	time.Sleep(300 * time.Millisecond)
	for i, point := range probe.Read(dir, []string{v.ID}) {
		var parts map[string]float64
		if err := json.Unmarshal(point.Parts, &parts); err != nil {
			t.Fatal(err)
		}
		if value, ok := parts[v.ID]; !ok || point.Capacity <= 0 || (i > 0 && value <= 0) {
			t.Fatalf("missing host attribution for metric %d: %s", i, point.Parts)
		}
	}
	t.Log("verified live host CPU, memory and disk attribution")
	// Simulate pressure without filling the filesystem. Keep it active
	// through the controller crash and the cold boot of the provisioned VM.
	critical := latest.Hardware[2] + 1
	action(Action{Op: "host", Name: latest.Host, Factor: latest.Factor, Resources: latest.Reserve, DiskLimits: &DiskLimits{Warning: critical + 1, Critical: critical}})
	if guest, ok := status(); !ok || guest.Phase != "running" || latest.DiskPressure != "critical" {
		t.Fatal("failed to simulate critical pressure around a running guest")
	}
	stop(manager)
	connect := func() *ssh.Client {
		// Exercise the runtime during a controller outage. The next controller
		// takes a new session, existing TCP streams must keep flowing.
		rc := runtimeClient{path: dir + "/runtime.sock"}
		list, _, e := rc.call(context.Background(), runtimeRequest{Op: "attach-v1"})
		if e != nil || len(list.Running) != 1 {
			t.Fatal("guest missing", e)
		}
		rc.session = list.Session
		conn, e := rc.guest(v.ID).Dial(context.Background(), 22)
		if e != nil {
			t.Fatal(e)
		}
		conn.SetDeadline(time.Now().Add(90 * time.Second))
		pub, _, _, _, e := ssh.ParseAuthorizedKey([]byte(v.HostKey))
		if e != nil {
			t.Fatal(e)
		}
		c, ch, requests, e := ssh.NewClientConn(conn, "guest:22", &ssh.ClientConfig{User: "root", HostKeyAlgorithms: []string{pub.Type()}, HostKeyCallback: ssh.FixedHostKey(pub), Auth: []ssh.AuthMethod{ssh.PublicKeys(signer)}})
		if e != nil {
			t.Fatal(e)
		}
		return ssh.NewClient(c, ch, requests)
	}
	shell := func(client *ssh.Client, cmd string) string {
		sh, e := client.NewSession()
		if e != nil {
			t.Fatal(e)
		}
		defer sh.Close()
		b, e := sh.Output(cmd)
		if e != nil {
			t.Fatal(e)
		}
		return strings.TrimSpace(string(b))
	}
	sshClient := connect()
	defer sshClient.Close()
	bootID := shell(sshClient, "echo saved >/root/marker && cat /proc/sys/kernel/random/boot_id")
	manager = controller()
	if wait("running").Started != v.Started {
		t.Fatal("uptime reset")
	}
	if e := manager.Process.Kill(); e != nil {
		t.Fatal(e)
	}
	manager.Wait()
	manager = controller()
	if wait("running").Started != v.Started || shell(sshClient, "cat /proc/sys/kernel/random/boot_id") != bootID {
		t.Fatal("VM restarted")
	}
	if cpuTest {
		checkPlacement(t, dir, v)
	}
	if latest.DiskPressure != "critical" {
		t.Fatal("pressure policy lost on controller restart")
	}
	t.Log("same SSH connection and guest boot ID across controller crash and reattach under critical disk pressure")
	stop(manager)
	sshClient.Close()
	stop(proc)
	proc = runtime()
	manager = controller()
	if wait("running").HostKey != v.HostKey {
		t.Fatal("host key changed")
	}
	stop(manager)
	fresh := connect()
	if shell(fresh, "cat /root/marker") != "saved" || shell(fresh, "cat /proc/sys/kernel/random/boot_id") == bootID {
		t.Fatal("failed cold boot recovery")
	}
	fresh.Close()
	if cpuTest {
		checkPlacement(t, dir, v)
	}
	t.Log("cold boot restored disk and SSH identity with new boot ID")
	manager = controller()
	action(Action{Op: "stop", ID: v.ID})
	if stopped := wait("stopped"); stopped.PinnedCPUs != "" {
		t.Fatal("pins not released")
	}
	if cpuTest {
		action(Action{Op: "cpu-mode", ID: v.ID, CPUMode: sharedCPU})
	}
	stop(manager)
	stop(proc)
	runtime()
	controller()
	if v, ok := status(); !ok || v.Phase != "stopped" {
		t.Fatal("stopped guest came back")
	}
	t.Log("stopped guest stayed stopped")
}

// Verify the masks the kernel actually applied, including non-vCPU threads.
func checkPlacement(t *testing.T, dir string, vms ...VM) {
	t.Helper()
	topo, err := hostCPUs()
	if err != nil {
		t.Fatal(err)
	}
	var specs []machineSpec
	for _, v := range vms {
		specs = append(specs, spec(v, &plan{}))
	}
	pools, err := topo.pools(specs)
	if err != nil {
		t.Fatal(err)
	}
	for i, v := range vms {
		f, e := os.Stat(dir + "/jails/firecracker/" + v.ID + "/root/firecracker")
		if e != nil {
			t.Fatal(e)
		}
		var pid string
		procs, _ := filepath.Glob("/proc/[0-9]*/exe")
		for _, p := range procs {
			if binary, e := os.Stat(p); e == nil && os.SameFile(f, binary) {
				pid = filepath.Dir(p)
				break
			}
		}
		if pid == "" {
			t.Fatal("Firecracker PID missing")
		}
		tasks, _ := filepath.Glob(pid + "/task/*")
		seen := 0
		for _, task := range tasks {
			tid, _ := strconv.Atoi(filepath.Base(task))
			comm, _ := os.ReadFile(task + "/comm")
			want := pools.mask(specs[i])
			if n, ok := strings.CutPrefix(strings.TrimSpace(string(comm)), "fc_vcpu "); ok {
				seen++
				if v.CPUMode == dedicatedCPU {
					index, _ := strconv.Atoi(n)
					want = []int{pools.pins[v.ID][index]}
				}
			}
			var mask unix.CPUSet
			if err := unix.SchedGetaffinity(tid, &mask); err != nil {
				t.Fatal(err)
			}
			var actual []int
			for _, id := range topo.Allowed {
				if mask.IsSet(id) {
					actual = append(actual, id)
				}
			}
			if !slices.Equal(actual, want) {
				t.Fatalf("%s %s allowed %v, want %v", v.Name, comm, actual, want)
			}
			t.Logf("%s %s allowed %v", v.CPUMode, strings.TrimSpace(string(comm)), actual)
		}
		if seen != v.CPU {
			t.Fatal("missing vCPU threads")
		}
	}
}
