package providers

import (
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
)

func Token(client, secret string) (string, error) {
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

func Enroll(client, secret, tag string) (string, error) {
	access, e := Token(client, secret)
	if e != nil {
		return "", e
	}
	var result struct{ Key string }
	body := object{"capabilities": object{"devices": object{"create": object{"reusable": false, "ephemeral": false, "preauthorized": true, "tags": []string{tag}}}}, "expirySeconds": 600}
	if e = request("POST", tsAPI+"/tailnet/-/keys", access, body, &result); e != nil {
		return "", e
	}
	if result.Key == "" {
		return "", errors.New("Tailscale did not issue an enrollment key")
	}
	return result.Key, nil
}

type Device struct {
	NodeID, Name, Hostname string
	Tags, Addresses        []string
}

func (d Device) Label() string {
	label, _, _ := strings.Cut(d.Name, ".")
	return label
}

func deviceURL(node string) string { return tsAPI + "/device/" + url.PathEscape(node) }

// A guest can report an arbitrary node ID. Bind it to the unique enrollment
// hostname before changing its DNS name or trusting the ID for cleanup.
func LookupNode(access, node, expected, tag, ip string, verified bool) (Device, error) {
	var d Device
	if err := request("GET", deviceURL(node), access, nil, &d); err != nil {
		return d, err
	}
	if d.NodeID != node || !slices.Contains(d.Tags, tag) ||
		(!verified && d.Hostname != expected && d.Label() != expected) ||
		(ip != "" && !slices.Contains(d.Addresses, ip)) {
		return d, errors.New("unverified device identity")
	}
	return d, nil
}

func SetNodeName(access, node, name string) error {
	set := func(label string) error {
		return request("POST", deviceURL(node)+"/name", access, object{"name": label}, nil)
	}
	err := set(name)
	var status *providerError
	if !errors.As(err, &status) || (status.status != 400 && status.status != 409 && status.status != 422) {
		return err
	}
	// Only add a suffix for a confirmed conflict. Never rename the incumbent.
	var list struct{ Devices []Device }
	if e := request("GET", tsAPI+"/tailnet/-/devices", access, nil, &list); e != nil {
		return e
	}
	taken := make(map[string]bool)
	for _, d := range list.Devices {
		if d.NodeID != node {
			taken[d.Label()] = true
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
