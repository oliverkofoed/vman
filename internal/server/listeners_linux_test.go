package server

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// A slow tailscaled during boot must neither block SSH nor delay shutdown.
func TestSSHWhileTailscalePending(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("SSH listener requires a root-owned socket directory")
	}
	pending := make(chan struct{})
	previous := localAPI
	localAPI = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		close(pending)
		<-r.Context().Done()
		return nil, r.Context().Err()
	})}
	defer func() { localAPI = previous }()
	cfg := Config{Port: 8443, Socket: t.TempDir() + "/dash.sock", Accounts: "root=admin@example.com", TailscaleHTTPS: true}
	app := Dashboard{API: func(w http.ResponseWriter, r *http.Request, identify func(*http.Request) string) {
		io.WriteString(w, identify(r))
	}}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	done := make(chan error, 1)
	go func() { done <- cfg.Serve(ctx, app, false) }()
	defer func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("shutdown: %v", err)
			}
		case <-time.After(2 * time.Second):
			t.Error("dashboard did not stop")
		}
	}()
	select {
	case <-pending:
	case <-ctx.Done():
		t.Fatal("no Tailscale status request")
	}
	tr := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", cfg.Socket)
	}}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr}
	for {
		req, err := http.NewRequestWithContext(ctx, "GET", "http://127.0.0.1:14321/v1/state", nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := client.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				t.Fatal(err)
			}
			time.Sleep(10 * time.Millisecond)
			continue
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || resp.StatusCode != 200 || strings.TrimSpace(string(body)) != "admin@example.com" {
			t.Fatalf("SSH identity: %d %q %v", resp.StatusCode, body, err)
		}
		break
	}
}
