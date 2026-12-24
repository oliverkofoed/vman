package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func main() {
	mode := "serve"
	if len(os.Args) > 1 {
		mode = os.Args[1]
	}
	if mode == "preview" {
		preview()
		return
	}
	if mode != "serve" && mode != "doctor" && mode != "runtime" {
		log.Fatal("usage: vman [serve|runtime|doctor|preview]")
	}
	flags := flag.NewFlagSet(mode, flag.ExitOnError)
	if defaultMachinesDir == "" {
		defaultMachinesDir = "/data/machines"
	}
	inherited := flags.Bool("inherited-lock", false, "use the startup lock passed by serve")
	external := flags.Bool("external-runtime", false, "require a separately supervised VM runtime")
	dir := flags.String("dir", defaultMachinesDir, "private VMAN directory")
	ownerEmail := flags.String("owner", "", "owner login for initial setup")
	port := flags.Int("port", 8443, "HTTPS port or local SSH forward port")
	socket := flags.String("ssh-socket", "", "Linux Unix socket for SSH dashboard access without host Tailscale")
	accounts := flags.String("ssh-accounts", "", "comma-separated SSH user=VMAN login mappings")
	var direct directConfig
	flags.StringVar(&direct.host, "https-host", "", "DNS name for direct HTTPS")
	flags.StringVar(&direct.ip, "https-ip", "", "IPv4 address for direct HTTPS")
	flags.StringVar(&direct.cert, "cert", "", "TLS certificate chain")
	flags.StringVar(&direct.key, "key", "", "TLS private key")
	flags.StringVar(&direct.logins, "login-dir", "", "private dashboard login directory")
	flags.Parse(os.Args[min(len(os.Args), 2):])
	if mode == "runtime" {
		os.Setenv("TMPDIR", *dir+"/tmp")
		ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer cancel()
		if err := runRuntime(ctx, *dir, *inherited); err != nil {
			log.Fatal(err)
		}
		return
	}
	var bootArgs []string
	flags.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "owner", "dir", "external-runtime", "inherited-lock":
		default:
			bootArgs = append(bootArgs, "--"+f.Name+"="+f.Value.String())
		}
	})
	if err := start(mode, *dir, *ownerEmail, *port, *socket, *accounts, direct, *external, bootArgs); err != nil {
		log.Fatal(err)
	}
}

var localAPI = &http.Client{Timeout: 45 * time.Second, Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
	return (&net.Dialer{}).DialContext(ctx, "unix", "/var/run/tailscale/tailscaled.sock")
}}}

func localGet(ctx context.Context, path string) ([]byte, error) {
	req, e := http.NewRequestWithContext(ctx, "GET", "http://local-tailscaled.sock/localapi/v0/"+path, nil)
	if e != nil {
		return nil, e
	}
	res, e := localAPI.Do(req)
	if e != nil {
		return nil, e
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("Tailscale local API returned %d", res.StatusCode)
	}
	return io.ReadAll(io.LimitReader(res.Body, 4<<20))
}
func self() (string, string, error) {
	data, e := localGet(context.Background(), "status?peers=false")
	if e != nil {
		return "", "", e
	}
	var status struct {
		Self struct {
			DNSName      string
			TailscaleIPs []string
		}
		CertDomains []string
	}
	if e = json.Unmarshal(data, &status); e != nil {
		return "", "", e
	}
	host := strings.TrimSuffix(status.Self.DNSName, ".")
	for _, a := range status.Self.TailscaleIPs {
		if ip, e := netip.ParseAddr(a); e == nil && netip.MustParsePrefix("100.64.0.0/10").Contains(ip) && domain(host) {
			if !slices.Contains(status.CertDomains, host) {
				return "", "", fmt.Errorf("Tailscale HTTPS is unavailable for %s. Enable HTTPS certificates in the tailnet DNS settings", host)
			}
			return host, a, nil
		}
	}
	return "", "", errors.New("join the server to Tailscale and enable MagicDNS")
}
func whois(r *http.Request) string {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	data, e := localGet(ctx, "whois?addr="+url.QueryEscape(r.RemoteAddr))
	if e != nil {
		return ""
	}
	var who struct {
		UserProfile struct{ LoginName string }
		Node        struct {
			Tags    []string
			Expired bool
		}
	}
	if json.Unmarshal(data, &who) != nil || len(who.Node.Tags) > 0 || who.Node.Expired {
		return ""
	}
	return who.UserProfile.LoginName
}
func start(mode, dir, email string, port int, socket, accounts string, direct directConfig, external bool, bootArgs []string) error {
	cap, problem := inspect(dir)
	var host, ip string
	var e error
	if direct.enabled() {
		if socket != "" || accounts != "" || port < 1 || port > 65535 {
			return errors.New("invalid direct HTTPS settings")
		}
		if mode == "doctor" || !external {
			if err := direct.validate(); err != nil {
				return err
			}
		}
		host, ip = direct.host, direct.ip
	} else if socket == "" {
		if accounts != "" {
			return errors.New("--ssh-accounts requires --ssh-socket")
		}
		if mode == "doctor" || !external {
			host, ip, e = self()
		}
	} else if port < 1 || port > 65535 {
		return errors.New("choose a valid local forward port")
	}
	if mode == "doctor" {
		build := processBuild()
		fmt.Printf("VMAN %s (revision %.12s)\n", build.Version, build.Revision)
		fmt.Printf("Storage %s\nCapacity %d CPUs, %d GiB RAM, %d GiB disk\n", dir, cap.CPU, cap.RAM, cap.Disk)
		if direct.enabled() {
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
		if external && direct.enabled() {
			if err := direct.validate(); err != nil {
				return nil, err
			}
		} else if external && socket == "" {
			host, ip, e = self()
			if e != nil {
				return nil, e
			}
			s.Lock()
			s.live.address = ip
			s.Unlock()
		}
		var ln net.Listener
		if socket != "" {
			ln, e = sshListener(socket, accounts, port, srv, s)
			if e == nil {
				log.Printf("VMAN SSH dashboard via %s, forward to 127.0.0.1:%d", socket, port)
			}
		} else {
			site := net.JoinHostPort(host, strconv.Itoa(port))
			if port == 443 {
				site = host
			}
			if direct.enabled() {
				ln, e = direct.listen(s, srv, site, net.JoinHostPort(ip, strconv.Itoa(port)))
			} else {
				srv.Handler = dashboardHandler(s, "https", site, whois, false)
				srv.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS13, GetCertificate: func(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
					if hello.ServerName != host {
						return nil, errors.New("expected Tailscale DNS name")
					}
					data, e := localGet(hello.Context(), "cert/"+host+"?type=pair")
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
func (s *Manager) liveAPI(w http.ResponseWriter, r *http.Request, identity func(*http.Request) string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	api := strings.HasPrefix(r.URL.Path, "/v1/vms")
	login := ""
	if !api {
		if r.Header.Get("X-VMAN") != "1" || r.Header.Get("Authorization") != "" {
			reject(w, 403, "Dashboard only")
			return
		}
		login = identity(r)
		if login == "" {
			reject(w, 403, "Dashboard sign-in required")
			return
		}
	}
	var q Action
	if r.URL.Path == "/v1/upload" && r.Method == "POST" {
		s.Lock()
		permitted := false
		for _, a := range s.Accounts {
			if !a.Suspended && strings.EqualFold(a.Email, login) {
				permitted = true
			}
		}
		s.Unlock()
		if !permitted {
			reject(w, 403, "No active VMAN account for this login")
			return
		}
		if !s.acquireTransfer() {
			reject(w, 429, "Too many uploads")
			return
		}
		http.NewResponseController(w).SetReadDeadline(time.Now().Add(15 * time.Minute))
		size := r.ContentLength
		if size < 0 {
			size = 8 << 30
		}
		s.Lock()
		headroom := s.diskFloor()
		spaceErr := s.checkSpace(size, "")
		if spaceErr == nil {
			s.live.transfers += size
		}
		s.Unlock()
		if spaceErr != nil {
			<-s.live.uploads
			reject(w, 422, spaceErr.Error())
			return
		}
		release := func() { s.Lock(); s.live.transfers -= size; s.Unlock(); <-s.live.uploads }
		f, err := os.CreateTemp(s.live.dir+"/tmp", "upload-")
		if err != nil {
			release()
			reject(w, 500, "Upload unavailable")
			return
		}
		defer os.Remove(f.Name())
		_, err = io.Copy(&diskWriter{file: f, headroom: headroom}, http.MaxBytesReader(w, r.Body, 8<<30))
		f.Close()
		release()
		if errors.Is(err, errDiskPressure) {
			reject(w, 422, err.Error())
			return
		}
		if err != nil {
			reject(w, 400, "Upload failed or exceeds 8 GiB")
			return
		}
		q = Action{Op: "import", Name: r.URL.Query().Get("name"), Public: r.URL.Query().Get("public") == "true", SHA: r.URL.Query().Get("sha256"), upload: f.Name()}
	} else if r.Method == "POST" {
		http.NewResponseController(w).SetReadDeadline(time.Now().Add(20 * time.Second))
		b, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 65536))
		if e != nil {
			reject(w, 400, "Invalid body")
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(b))
		if !api && (r.URL.Path != "/v1/action" && r.URL.Path != "/v1/terminal-ticket" || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") || json.Unmarshal(b, &q) != nil) {
			reject(w, 400, "Invalid action")
			return
		}
	} else if !api && (r.Method != "GET" || r.URL.Path != "/v1/state" && r.URL.Path != "/v1/history" && r.URL.Path != "/v1/boot-log") {
		reject(w, 404, "Unknown endpoint")
		return
	}
	s.Lock()
	if !api {
		q.Actor = ""
		for _, a := range s.Accounts {
			if !a.Suspended && strings.EqualFold(a.Email, login) {
				q.Actor = a.ID
			}
		}
		if q.Actor == "" {
			s.Unlock()
			reject(w, 403, "No active VMAN account for this login")
			return
		}
		if r.URL.Path == "/v1/terminal-ticket" || r.URL.Path == "/v1/boot-log" {
			s.guestPage(w, r, q)
			return
		}
		if r.URL.Path == "/v1/history" {
			value, e := s.archived(q.Actor, r.URL.Query())
			s.Unlock()
			if e != nil {
				reject(w, 400, e.Error())
				return
			}
			json.NewEncoder(w).Encode(value)
			return
		}
		if r.Method == "GET" {
			data, e := json.Marshal(s.view(q.Actor))
			s.Unlock()
			if e != nil {
				reject(w, 500, "Cannot serialize state")
				return
			}
			w.Write(data)
			return
		}
	}
	if !api {
		if q.Op == "import" || q.Op == "snapshot" {
			if err := s.stage(&q); err != nil {
				s.Unlock()
				reject(w, 422, err.Error())
				return
			}
			defer os.Remove(q.staged)
		}
		if q.Op == "cache" || q.Op == "update" {
			_, err := s.imageAction(q)
			if err == nil {
				err = s.save()
			}
			s.Unlock()
			if err != nil {
				reject(w, 422, err.Error())
				return
			}
			w.Write([]byte("null"))
			return
		}
	}
	before, e := s.encode()
	if e != nil {
		s.Unlock()
		reject(w, 500, "Cannot serialize store")
		return
	}
	result := &apiResult{Code: 200, header: make(http.Header)}
	if api {
		s.vmAPI(result, r)
	} else {
		key := r.Header.Get("Idempotency-Key")
		if key != "" {
			key = "dashboard/" + q.Actor + "/" + key
			if q.Op != "create" {
				key = q.Op + "/" + q.ID + "/" + key
			}
		}
		var value any
		if old, ok := s.requests[key]; q.idempotent() && ok {
			value = old
		} else {
			value, e = s.apply(q)
			if e == nil && q.idempotent() && key != "" {
				s.requests[key] = value.(VM)
			}
		}
		if e != nil {
			reject(result, 422, e.Error())
		} else {
			json.NewEncoder(result).Encode(value)
		}
	}
	if result.Code < 400 && r.Method != "GET" {
		s.pruneDNS()
		e = s.save()
	}
	if result.Code >= 400 || e != nil {
		if err := s.restore(before); err != nil {
			panic(err)
		}
		if result.Code < 400 {
			s.Unlock()
			reject(w, 500, "Unable to persist changes")
			return
		}
	}
	s.Unlock()
	w.WriteHeader(result.Code)
	w.Write(result.Body.Bytes())
}

// Buffer API output until its state change and idempotency record are durable.
type apiResult struct {
	Code   int
	Body   bytes.Buffer
	header http.Header
}

func (a *apiResult) Header() http.Header         { return a.header }
func (a *apiResult) WriteHeader(code int)        { a.Code = code }
func (a *apiResult) Write(b []byte) (int, error) { return a.Body.Write(b) }

func dashboardHandler(s *Manager, scheme, site string, login func(*http.Request) string, requirePeer bool) http.Handler {
	mux := http.NewServeMux()
	d, _ := fs.Sub(web, "static/dist")
	mux.Handle("/", http.FileServer(http.FS(d)))
	mux.HandleFunc("/v1/terminal", func(w http.ResponseWriter, r *http.Request) { s.terminal(w, r, login) })
	mux.HandleFunc("/v1/", func(w http.ResponseWriter, r *http.Request) { s.liveAPI(w, r, login) })
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != site || r.Header.Get("Origin") != "" && r.Header.Get("Origin") != scheme+"://"+site || requirePeer && login(r) == "" {
			http.Error(w, "access denied", 403)
			return
		}
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		mux.ServeHTTP(w, r)
	})
}
