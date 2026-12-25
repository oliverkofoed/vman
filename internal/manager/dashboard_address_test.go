package manager

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDashboardAddressPerListener(t *testing.T) {
	app := testManager(t).dashboard()
	login := func(*http.Request) string { return testOwner }
	const site = "vman.example.ts.net:8443"
	const local = "127.0.0.1:14321"
	https := app.Handler("https", site, login, false)
	ssh := app.Handler("http", local, login, true)
	check := func(handler http.Handler, origin string, addr net.Addr, want string) {
		t.Helper()
		ctx := context.WithValue(t.Context(), http.LocalAddrContextKey, addr)
		r := httptest.NewRequestWithContext(ctx, "GET", origin+"/v1/state", nil)
		r.Header.Set("X-VMAN", "1")
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		var data struct{ Address *string }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &data) != nil || data.Address == nil || *data.Address != want {
			t.Fatalf("%s: status %d, expected dashboard address %q", origin, w.Code, want)
		}
	}
	ip := &net.TCPAddr{IP: net.ParseIP("100.64.0.8"), Port: 8443}
	check(https, "https://"+site, ip, "100.64.0.8")
	check(ssh, "http://"+local, &net.UnixAddr{}, "")
	check(https, "https://"+site, ip, "100.64.0.8")
}
