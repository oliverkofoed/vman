package providers

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/url"
	"regexp"

	"vman/internal/identity"
)

type Zone struct {
	ID, Account, Token, Tunnel, Secret string
	UID                                int
	Records                            map[string]string
}

func NewZone(name, token string, uid int) (Zone, error) {
	z := Zone{Token: token, UID: uid, Records: map[string]string{}}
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
	if e := request("POST", cfAPI+"/accounts/"+z.Account+"/cfd_tunnel", token, object{"name": "vman-" + identity.NewID(), "config_src": "local", "tunnel_secret": z.Secret}, &res); e != nil {
		return z, e
	}
	z.Tunnel = res.Result.ID
	if !regexp.MustCompile("^[0-9a-f-]{36}$").MatchString(z.Tunnel) {
		return z, errors.New("Cloudflare did not issue a tunnel ID")
	}
	return z, nil
}

func (z Zone) Publish(host string) error {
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
