package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"

	"vman/internal/identity"
)

var localAPI = &http.Client{Timeout: 45 * time.Second, Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
	return (&net.Dialer{}).DialContext(ctx, "unix", "/var/run/tailscale/tailscaled.sock")
}}}

func LocalGet(ctx context.Context, path string) ([]byte, error) {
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

func self(ctx context.Context) (string, string, error) {
	data, e := LocalGet(ctx, "status?peers=false")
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
		if ip, e := netip.ParseAddr(a); e == nil && netip.MustParsePrefix("100.64.0.0/10").Contains(ip) && identity.Domain(host) {
			if !slices.Contains(status.CertDomains, host) {
				return "", "", fmt.Errorf("Tailscale HTTPS is unavailable for %s. Enable HTTPS certificates in the tailnet DNS settings", host)
			}
			return host, a, nil
		}
	}
	return "", "", errors.New("join the server to Tailscale and enable MagicDNS")
}

func Whois(r *http.Request) string {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	data, e := LocalGet(ctx, "whois?addr="+url.QueryEscape(r.RemoteAddr))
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
