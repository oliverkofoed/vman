package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestDirectDashboard(t *testing.T) {
	s := testManager(t)
	codes := t.TempDir()
	file := codes + "/" + testOwner + ".code"
	code := randomSecret()
	if err := os.WriteFile(file, []byte(code), 0600); err != nil {
		t.Fatal(err)
	}
	const host = "server.example.com:9443"
	a := &directAuth{dir: codes, sessions: map[string]webSession{}}
	app := a.handler(s, host)
	request := func(method, path, data, session, origin string, want int) string {
		t.Helper()
		r := httptest.NewRequest(method, "https://"+host+path, strings.NewReader(data))
		r.Header.Set("X-VMAN", "1")
		r.Header.Set("X-VMAN-Session", session)
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s: expected %d got %d", path, want, w.Code)
		}
		return w.Body.String()
	}
	request("GET", "/v1/state", "", "", "", 401)
	request("POST", "/v1/login", `{"code":"x"}`, "", "", 401)
	input := `{"code":"` + code + `"}`
	request("POST", "/v1/login", input, "", "https://wrong.example.com", 403)
	login := func() string {
		var result struct{ Session string }
		res := request("POST", "/v1/login", input, "", "https://"+host, 200)
		if json.Unmarshal([]byte(res), &result) != nil || result.Session == "" || result.Session == code {
			t.Fatal("no session issued")
		}
		return result.Session
	}
	token := login()
	request("GET", "/v1/state", "", token, "", 200)
	request("GET", "/v1/vms", "", token, "", 401)
	request("POST", "/v1/logout", "", token, "", 204)
	request("GET", "/v1/state", "", token, "", 403)
	token = login()
	if err := os.WriteFile(file, []byte(randomSecret()), 0600); err != nil {
		t.Fatal(err)
	}
	request("GET", "/v1/state", "", token, "", 403)
}

func TestTailscaleDashboardCertificateDomain(t *testing.T) {
	previous := localAPI
	t.Cleanup(func() { localAPI = previous })
	const host = "vman.example.ts.net"
	var domains []string
	localAPI = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.RequestURI() != "/localapi/v0/status?peers=false" {
			t.Fatalf("unexpected Tailscale request %v", r.URL)
		}
		data, _ := json.Marshal(map[string]any{
			"Self":        map[string]any{"DNSName": host + ".", "TailscaleIPs": []string{"100.80.20.10"}},
			"CertDomains": domains,
		})
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(data))}, nil
	})}
	for _, domains = range [][]string{nil, {"other.example.ts.net"}} {
		if _, _, err := self(); err == nil || !strings.Contains(err.Error(), "HTTPS certificates") {
			t.Fatalf("missing HTTPS guidance: %v", err)
		}
	}
	domains = []string{host}
	if name, ip, err := self(); err != nil || name != host || ip != "100.80.20.10" {
		t.Fatal(name, ip, err)
	}
}
