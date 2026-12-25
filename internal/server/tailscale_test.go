package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (rt roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return rt(r) }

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
		if _, _, err := self(t.Context()); err == nil || !strings.Contains(err.Error(), "HTTPS certificates") {
			t.Fatalf("missing HTTPS guidance: %v", err)
		}
	}
	domains = []string{host}
	if name, ip, err := self(t.Context()); err != nil || name != host || ip != "100.80.20.10" {
		t.Fatal(name, ip, err)
	}
}
