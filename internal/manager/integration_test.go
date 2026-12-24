package manager

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"vman/internal/microvm"
	"vman/internal/seed"
)

func testManager(t *testing.T) *Manager {
	t.Helper()
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	os.Chmod(dir, 0700)
	s, e := openStore(dir, testOwner, Resources{16, 32, 120})
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(s.live.close)
	return s
}

type destination struct {
	microvm.Instance
	listener string
}

func (d destination) Dial(ctx context.Context, _ int) (net.Conn, error) {
	return (&net.Dialer{}).DialContext(ctx, "tcp", d.listener)
}

func TestTenantProxy(t *testing.T) {
	s := testManager(t)
	for _, id := range []string{"a", "b", "foreign"} {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, id) }))
		defer ts.Close()
		acct := liveOwner
		if id == "foreign" {
			acct = "user"
		}
		s.VMs = append(s.VMs, VM{ID: id, Account: acct, Runtime: Runtime{Phase: "running"}})
		s.live.running[id] = destination{listener: ts.Listener.Addr().String()}
	}
	s.Routes = []Route{{"web", liveOwner, "web.example.com", "/", []Target{{"a", 80}, {"b", 80}}}, {"api", liveOwner, "web.example.com", "/api", []Target{{"b", 81}}}, {"bad", liveOwner, "web.example.com", "/bad", []Target{{"foreign", 80}}}}
	p := proxy{manager: s, account: liveOwner, domain: "example.com"}
	get := func(path string, code int, body string) {
		t.Helper()
		w := httptest.NewRecorder()
		p.ServeHTTP(w, httptest.NewRequest("GET", "https://web.example.com"+path, nil))
		if w.Code != code || body != "" && w.Body.String() != body {
			t.Fatalf("%s: %d %q", path, w.Code, w.Body)
		}
	}
	get("/", 200, "a")
	get("/", 200, "b")
	get("/api/test", 200, "b")
	get("/apix", 200, "a")
	get("/bad", 503, "")
	s.VMs[1].Phase = "stopped"
	get("/", 200, "a")
	get("/api", 503, "")
}

type roundTrip func(*http.Request) (*http.Response, error)

func (rt roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return rt(r) }
func TestLiveImages(t *testing.T) {
	s := testManager(t)
	data := make([]byte, 4096)
	data[1080] = 0x53
	data[1081] = 0xef
	upload := func(hash string, code int) {
		r := httptest.NewRequest("POST", "/v1/upload?name=test&sha256="+hash, bytes.NewReader(data))
		w := httptest.NewRecorder()
		r.Header.Set("X-VMAN", "1")
		s.liveAPI(w, r, func(*http.Request) string { return testOwner })
		if w.Code != code {
			t.Fatal(w.Code, w.Body)
		}
	}
	upload(strings.Repeat("a", 64), 422)
	if len(s.Images) != 0 {
		t.Fatal("accepted bad digest")
	}
	upload(fmt.Sprintf("%x", sha256.Sum256(data)), 200)
	b, e := os.ReadFile(s.imagePath(s.Images[0].ID))
	if e != nil || !bytes.Equal(b, data) {
		t.Fatal(e)
	}
	for _, u := range []string{"https://127.0.0.1/", "http://example.org/", "https://169.254.169.254/", "https://100.64.1.1/"} {
		if _, e := publicDownload(u); e == nil {
			t.Fatal("accepted internal URL")
		}
	}
}

func TestExpirationBeforeBoot(t *testing.T) {
	s := testManager(t)
	s.VMs = []VM{{ID: "vm-expire", Account: liveOwner, Started: 11, Expires: 12, Runtime: Runtime{Phase: "running"}}}
	s.live.Plans["vm-expire"] = &plan{Provisioned: true}
	s.live.launch = func(microvm.Boot) (microvm.Instance, error) { panic("expired VM launched") }
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	for i := 0; i < 50; i++ {
		s.Lock()
		empty := len(s.VMs) == 0
		s.Unlock()
		if empty {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("expiry requires no requests")
}

func TestMetricPeaks(t *testing.T) {
	s := testManager(t)
	v := VM{ID: "test", Resources: Resources{1, 1, 4}}
	for _, ram := range []uint64{1 << 29, 1 << 28} {
		s.measure(v, seed.Report{RAM: ram})
	}
	data := s.history([]VM{v})["test"]
	for _, k := range []string{"15", "360", "2520", "10800"} {
		if len(data[k]) == 0 || data[k][0][2] != 50 {
			b, _ := json.Marshal(data)
			t.Fatal(string(b))
		}
	}
}

func TestConnectorCredentials(t *testing.T) {
	dir := os.Getenv("VMAN_CONNECTOR_TEST")
	if dir == "" {
		t.Skip("requires disposable root directory with cloudflared")
	}
	d, err := os.MkdirTemp(dir, "tunnel-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(d)
	const uid = 405303
	if err = os.Chown(d, uid, uid); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(d+"/config.yml", []byte(`{"ingress":[{"service":"unix:/proc/self/fd/4/proxy.sock"}]}`), 0644); err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(d+"/config.yml", 0644); err != nil {
		t.Fatal(err)
	}
	if err = connectorExec(context.Background(), dir+"/bin/cloudflared", d, uid, "tunnel", "--config", "/proc/self/fd/4/config.yml", "ingress", "validate"); err != nil {
		t.Fatal(err)
	}
}
