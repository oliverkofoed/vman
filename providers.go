package main

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
)

type object = map[string]any
type zone struct {
	ID, Account, Token, Tunnel, Secret string
	UID                                int
	Records                            map[string]string
}
type removal struct {
	Node, Client, Secret, Hostname, Tag, IP string
	NodeVerified                            bool
	Zone                                    zone
	Record                                  string
}

var provider = &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

const tsAPI = "https://api.tailscale.com/api/v2"
const cfAPI = "https://api.cloudflare.com/client/v4"

type providerError struct {
	host   string
	status int
}

func (e *providerError) Error() string {
	return fmt.Sprintf("%s returned %d, check credentials and permissions", e.host, e.status)
}

func request(method, endpoint, token string, body, out any) error {
	var r io.Reader
	content := "application/json"
	if form, ok := body.(url.Values); ok {
		r = strings.NewReader(form.Encode())
		content = "application/x-www-form-urlencoded"
	} else if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, endpoint, r)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", content)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := provider.Do(req)
	if err != nil {
		return errors.New("provider unavailable")
	}
	defer res.Body.Close()
	if method == "DELETE" && res.StatusCode == 404 {
		return nil
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return &providerError{req.URL.Host, res.StatusCode}
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(out)
}
func tsToken(client, secret string) (string, error) {
	var result struct {
		Token string `json:"access_token"`
	}
	err := request("POST", tsAPI+"/oauth/token", "", url.Values{"client_id": {client}, "client_secret": {secret}, "grant_type": {"client_credentials"}}, &result)
	if err != nil {
		return "", err
	}
	if result.Token == "" {
		return "", errors.New("missing OAuth token")
	}
	return result.Token, nil
}
func (p profile) enroll() (string, error) {
	access, e := tsToken(p.Client, p.Secret)
	if e != nil {
		return "", e
	}
	var result struct{ Key string }
	body := object{"capabilities": object{"devices": object{"create": object{"reusable": false, "ephemeral": false, "preauthorized": true, "tags": []string{p.Tag}}}}, "expirySeconds": 600}
	if e = request("POST", tsAPI+"/tailnet/-/keys", access, body, &result); e != nil {
		return "", e
	}
	if result.Key == "" {
		return "", errors.New("Tailscale did not issue an enrollment key")
	}
	return result.Key, nil
}

type tailDevice struct {
	NodeID, Name, Hostname string
	Tags, Addresses        []string
}

func (d tailDevice) label() string {
	label, _, _ := strings.Cut(d.Name, ".")
	return label
}

func deviceURL(node string) string { return tsAPI + "/device/" + url.PathEscape(node) }

// A guest can report an arbitrary node ID. Bind it to the unique enrollment
// hostname before changing its DNS name or trusting the ID for cleanup.
func lookupNode(access, node, expected, tag, ip string, verified bool) (tailDevice, error) {
	var d tailDevice
	if err := request("GET", deviceURL(node), access, nil, &d); err != nil {
		return d, err
	}
	if d.NodeID != node || !slices.Contains(d.Tags, tag) ||
		(!verified && d.Hostname != expected && d.label() != expected) ||
		(ip != "" && !slices.Contains(d.Addresses, ip)) {
		return d, errors.New("unverified device identity")
	}
	return d, nil
}

func setNodeName(access, node, name string) error {
	set := func(label string) error {
		return request("POST", deviceURL(node)+"/name", access, object{"name": label}, nil)
	}
	err := set(name)
	var status *providerError
	if !errors.As(err, &status) || (status.status != 400 && status.status != 409 && status.status != 422) {
		return err
	}
	// Only add a suffix for a confirmed conflict. Never rename the incumbent.
	var list struct{ Devices []tailDevice }
	if e := request("GET", tsAPI+"/tailnet/-/devices", access, nil, &list); e != nil {
		return e
	}
	taken := make(map[string]bool)
	for _, d := range list.Devices {
		if d.NodeID != node {
			taken[d.label()] = true
		}
	}
	if !taken[name] {
		return err
	}
	for i := 1; ; i++ {
		suffix := fmt.Sprintf("-%d", i)
		label := name[:min(len(name), 63-len(suffix))] + suffix
		if !taken[label] {
			return set(label)
		}
	}
}

func (r removal) clean() error {
	if r.Node != "" {
		access, e := tsToken(r.Client, r.Secret)
		if e != nil {
			return e
		}
		if _, e = lookupNode(access, r.Node, r.Hostname, r.Tag, r.IP, r.NodeVerified); e != nil {
			var status *providerError
			if errors.As(e, &status) && status.status == http.StatusNotFound {
				return nil
			}
			return e
		}
		return request("DELETE", deviceURL(r.Node), access, nil, nil)
	}
	z := r.Zone
	endpoint := "/accounts/" + z.Account + "/cfd_tunnel/" + z.Tunnel
	if r.Record != "" {
		endpoint = "/zones/" + z.ID + "/dns_records/" + r.Record
	}
	return request("DELETE", cfAPI+endpoint, z.Token, nil, nil)
}
func newZone(name, token string, uid int) (zone, error) {
	z := zone{Token: token, UID: uid, Records: map[string]string{}}
	var zones struct {
		Result []struct {
			ID, Name string
			Account  struct{ ID string }
		}
	}
	if e := request("GET", cfAPI+"/zones?name="+url.QueryEscape(name), token, nil, &zones); e != nil {
		return z, e
	}
	if len(zones.Result) != 1 || zones.Result[0].Name != name {
		return z, errors.New("no matching Cloudflare zone")
	}
	z.ID = zones.Result[0].ID
	z.Account = zones.Result[0].Account.ID
	key := make([]byte, 32)
	rand.Read(key)
	z.Secret = base64.StdEncoding.EncodeToString(key)
	var res struct{ Result struct{ ID string } }
	if e := request("POST", cfAPI+"/accounts/"+z.Account+"/cfd_tunnel", token, object{"name": "vman-" + makeID(), "config_src": "local", "tunnel_secret": z.Secret}, &res); e != nil {
		return z, e
	}
	z.Tunnel = res.Result.ID
	if !regexp.MustCompile("^[0-9a-f-]{36}$").MatchString(z.Tunnel) {
		return z, errors.New("Cloudflare did not issue a tunnel ID")
	}
	return z, nil
}
func (z zone) publish(host string) error {
	if z.Records[host] != "" {
		return nil
	}
	var res struct{ Result struct{ ID string } }
	e := request("POST", cfAPI+"/zones/"+z.ID+"/dns_records", z.Token, object{"name": host, "type": "CNAME", "content": z.Tunnel + ".cfargotunnel.com", "proxied": true}, &res)
	if e != nil {
		return e
	}
	if res.Result.ID == "" {
		return errors.New("Cloudflare did not create DNS record")
	}
	z.Records[host] = res.Result.ID
	return nil
}
func (s *Manager) routeAction(q Action) (any, error) {
	p := s.profile(q.Actor)
	switch q.Op {
	case "domain":
		if q.Value == "" || !domain(q.Name) {
			return nil, errors.New("provide a valid domain and Cloudflare token")
		}
		for _, a := range s.Accounts {
			for _, d := range a.Domains {
				if d == q.Name || strings.HasSuffix(q.Name, "."+d) || strings.HasSuffix(d, "."+q.Name) {
					return nil, errors.New("overlapping zone")
				}
			}
		}
		s.next++
		z, e := newZone(q.Name, q.Value, 400000+s.next)
		if e != nil {
			return nil, e
		}
		p.Zones[q.Name] = z
	case "remove-domain":
		if _, e := s.applyAction(q); e != nil {
			return nil, e
		}
		if z, ok := p.Zones[q.Name]; ok {
			s.live.Pending[makeID()] = removal{Zone: z}
			delete(p.Zones, q.Name)
		}
		return nil, nil
	case "publish":
		r := q.Route
		if len(r.Targets) > 16 || strings.ContainsAny(r.Path, "%\\\r\n") || path.Clean(r.Path) != r.Path {
			return nil, errors.New("use a canonical path and at most 16 targets")
		}
		for _, t := range r.Targets {
			if t.Port == 9988 {
				return nil, errors.New("guest control port is reserved")
			}
		}
		if _, e := s.applyAction(q); e != nil {
			return nil, e
		}
		for name, z := range p.Zones {
			if name == r.Host || strings.HasSuffix(r.Host, "."+name) {
				return nil, z.publish(r.Host)
			}
		}
		return nil, errors.New("connect the Cloudflare zone first")
	}
	return s.applyAction(q)
}
func (s *Manager) pruneDNS() {
	for id, p := range s.live.Profiles {
		for _, z := range p.Zones {
			for host, record := range z.Records {
				if !slices.ContainsFunc(s.Routes, func(r Route) bool { return r.Account == id && r.Host == host }) {
					delete(z.Records, host)
					s.live.Pending[makeID()] = removal{Zone: z, Record: record}
				}
			}
		}
	}
}
