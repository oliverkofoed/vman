package manager

import (
	"errors"
	"path"
	"slices"
	"strings"

	"vman/internal/identity"
	"vman/internal/providers"
)

func (s *Manager) routeAction(q Action) (any, error) {
	p := s.profile(q.Actor)
	switch q.Op {
	case "domain":
		if q.Value == "" || !identity.Domain(q.Name) {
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
		z, e := providers.NewZone(q.Name, q.Value, 400000+s.next)
		if e != nil {
			return nil, e
		}
		p.Zones[q.Name] = z
	case "remove-domain":
		if _, e := s.applyAction(q); e != nil {
			return nil, e
		}
		if z, ok := p.Zones[q.Name]; ok {
			s.live.Pending[identity.NewID()] = providers.Removal{Zone: z}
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
				return nil, z.Publish(r.Host)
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
					s.live.Pending[identity.NewID()] = providers.Removal{Zone: z, Record: record}
				}
			}
		}
	}
}
