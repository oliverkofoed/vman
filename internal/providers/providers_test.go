package providers

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (rt roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return rt(r) }
func TestProviderContracts(t *testing.T) {
	old := Client
	defer func() { Client = old }()
	Client = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		data := "{}"
		switch r.URL.Path {
		case "/api/v2/oauth/token":
			data = `{"access_token":"auth"}`
		case "/api/v2/tailnet/-/keys":
			if r.Header.Get("Authorization") != "Bearer auth" {
				t.Fatal("missing access token")
			}
			b, _ := io.ReadAll(r.Body)
			if !bytes.Contains(b, []byte(`"reusable":false`)) || !bytes.Contains(b, []byte("tag:vman")) {
				t.Fatal("wrong key policy")
			}
			data = `{"key":"one-time"}`
		case "/client/v4/zones":
			data = `{"result":[{"name":"example.com","id":"zone","account":{"id":"account"}}]}`
		case "/client/v4/accounts/account/cfd_tunnel":
			data = `{"result":{"id":"00000000-0000-0000-0000-000000000001"}}`
		case "/client/v4/zones/zone/dns_records":
			data = `{"result":{"id":"record"}}`
		default:
			t.Fatalf("unexpected provider call %s", r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(data))}, nil
	})}

	if k, e := Enroll("client", "secret", "tag:vman"); e != nil || k != "one-time" {
		t.Fatal(k, e)
	}
	z, e := NewZone("example.com", "token", 500001)
	if e != nil {
		t.Fatal(e)
	}
	if e = z.Publish("web.example.com"); e != nil || z.Records["web.example.com"] != "record" {
		t.Fatal("DNS mapping", e)
	}
}
