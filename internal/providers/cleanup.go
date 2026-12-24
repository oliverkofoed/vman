package providers

import (
	"errors"
	"net/http"
)

type Removal struct {
	Node, Client, Secret, Hostname, Tag, IP string
	NodeVerified                            bool
	Zone                                    Zone
	Record                                  string
}

func (r Removal) Clean() error {
	if r.Node != "" {
		access, e := Token(r.Client, r.Secret)
		if e != nil {
			return e
		}
		if _, e = LookupNode(access, r.Node, r.Hostname, r.Tag, r.IP, r.NodeVerified); e != nil {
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
