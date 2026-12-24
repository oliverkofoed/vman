package manager

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"vman/internal/identity"
)

var errMissing = errors.New("Resource not found")

func (s *Manager) applyAction(q Action) (any, error) {
	now := time.Now().Unix()

	q.Name = strings.TrimSpace(q.Name)
	if s.live != nil && q.Op == "account" && q.Person.ID == "" {
		q.Person.Tail = ""
		q.Person.Domains = []string{}
		q.Person.Keys = []string{}
	}
	if q.Actor == "" {
		q.Actor = owner
	}
	who := slices.IndexFunc(s.Accounts, func(a Account) bool { return a.ID == q.Actor })
	if who < 0 {
		return nil, errMissing
	}
	a := &s.Accounts[who]
	if a.Suspended {
		return nil, errors.New("account suspended")
	}
	admin := s.isAdmin(q.Actor)
	can := func(id string) bool { return admin || id == a.ID }
	switch q.Op {
	case "startup":
		if !admin || q.Enabled == nil {
			return nil, errors.New("only server admins can change startup")
		}
		if s.live == nil {
			s.Startup = &startupStatus{Enabled: *q.Enabled}
			return nil, nil
		}
		if err := s.live.startup.set(*q.Enabled); err != nil {
			return nil, err
		}
		s.record("Updated boot settings", s.Host, q.Actor, "")
		return nil, nil
	case "resize":
		return s.resize(q, admin)
	case "restart-policy":
		return s.policy(q, admin)
	case "suspend":
		return s.suspend(q, admin)
	case "clone":
		if err := s.prepareClone(&q); err != nil {
			return nil, err
		}
		return s.applyAction(q)
	case "cpu-mode":
		return s.changeCPU(q.ID, a.ID, q.CPUMode, admin)
	case "create":
		return s.createVM(q, a, now)
	case "start", "stop", "reboot", "delete":
		for i, v := range s.VMs {
			if v.ID == q.ID && can(v.Account) {
				if s.live != nil {
					return s.changePower(i, q.Op)
				}
				return s.previewPower(q, i, v, now)
			}
		}
		return nil, errMissing
	case "cache", "update", "remove-image":
		for i, m := range s.Images {
			if m.ID == q.ID && (m.Owner == a.ID || m.Owner == "" && (admin || q.Op == "cache")) {
				switch q.Op {
				case "remove-image":
					if m.Source == "Catalog" {
						s.Images[i].Cached = false
					} else {
						s.Images = slices.Delete(s.Images, i, i+1)
					}
				case "cache":
					s.Images[i].Cached = true
				case "update":
					s.Images[i].History = append([]string{m.Version}, m.History...)
					s.Images[i].Version = strings.Split(m.Version, "+")[0] + "+" + strconv.Itoa(len(m.History)+2)
				}
				s.record(map[string]string{"cache": "Image cached", "update": "Image updated", "remove-image": "Image removed"}[q.Op], m.Name, a.ID, "")
				return nil, nil
			}
		}
		return nil, errMissing
	case "import", "snapshot":
		return s.previewImage(q, a, admin)
	case "publish":
		r := q.Route
		r.Account = a.ID
		if !identity.Domain(r.Host) || !slices.ContainsFunc(a.Domains, func(d string) bool { return d == r.Host || strings.HasSuffix(r.Host, "."+d) }) {
			return nil, errors.New("Choose a connected domain")
		}
		if !strings.HasPrefix(r.Path, "/") || strings.ContainsAny(r.Path, " ?#") || len(r.Targets) == 0 {
			return nil, errors.New("Add a path and at least one target")
		}
		for _, t := range r.Targets {
			if t.Port < 1 || t.Port > 65535 || !slices.ContainsFunc(s.VMs, func(v VM) bool { return v.ID == t.VM && v.Account == a.ID }) {
				return nil, errors.New("Invalid VM or port")
			}
		}
		ix := -1
		for i, x := range s.Routes {
			if x.ID == r.ID && x.Account == a.ID {
				ix = i
			} else if x.Host == r.Host && x.Path == r.Path {
				return nil, errors.New("Route already exists")
			}
		}
		if ix < 0 {
			r.ID = identity.NewID()
			s.Routes = append(s.Routes, r)
		} else {
			s.Routes[ix] = r
		}
		s.record("Route published", r.Host+r.Path, a.ID, "")
	case "unpublish":
		for i, r := range s.Routes {
			if r.ID == q.ID && r.Account == a.ID {
				s.Routes = slices.Delete(s.Routes, i, i+1)
				s.record("Route removed", r.Host+r.Path, a.ID, "")
				return nil, nil
			}
		}
		return nil, errMissing
	case "account":
		if !admin {
			return nil, errMissing
		}
		return nil, s.saveAccount(q)
	case "host":
		if !admin || !identity.Hostname.MatchString(q.Name) || q.Factor < 1 || q.Factor > 4 {
			return nil, errors.New("Invalid server configuration")
		}
		if err := s.checkCapacity(s.Accounts, s.VMs, q.Resources, q.Factor, q.Disk != s.Reserve.Disk); err != nil {
			return nil, err
		}
		if q.DiskLimits != nil {
			if err := q.DiskLimits.validate(); err != nil {
				return nil, err
			}
			s.DiskLimits = *q.DiskLimits
		}
		s.Host = q.Name
		s.Reserve = q.Resources
		s.Factor = q.Factor
		s.record("Server updated", q.Name, a.ID, "")
	case "domain", "key", "tail", "remove-domain", "remove-key":
		switch q.Op {
		case "domain":
			if !identity.Domain(q.Name) {
				return nil, errors.New("Enter a valid domain")
			}
			for _, x := range s.Accounts {
				if slices.Contains(x.Domains, q.Name) {
					return nil, errors.New("Domain already connected")
				}
			}
			a.Domains = append(a.Domains, q.Name)
		case "remove-domain":
			for _, r := range s.Routes {
				if r.Account == a.ID && (r.Host == q.Name || strings.HasSuffix(r.Host, "."+q.Name)) {
					return nil, errors.New("Remove this domain’s routes first")
				}
			}
			a.Domains = slices.DeleteFunc(a.Domains, func(d string) bool { return d == q.Name })
		case "key":
			if q.Name == "" || slices.Contains(a.Keys, q.Name) {
				return nil, errors.New("Use a unique key name")
			}
			a.Keys = append(a.Keys, q.Name)
		case "remove-key":
			a.Keys = slices.DeleteFunc(a.Keys, func(k string) bool { return k == q.Name })
		case "tail":
			if q.Name != "" && !identity.Domain(q.Name) {
				return nil, errors.New("Enter a valid tailnet name")
			}
			a.Tail = q.Name
		}
		s.record("Connection updated", q.Name, a.ID, "")
	case "open-agent":
		return s.openAgent(a, q.ID)
	case "agent":
		if q.Name != "" && q.Grant.Count == 0 {
			return s.createAgent(a, q.Name)
		}
		return s.newGrant(a.ID, q.Grant)
	case "revoke-agent":
		for i, g := range s.Agents {
			if g.ID == q.ID && a.ID == g.Account && g.Revoked == 0 {
				s.invalidate(g.ID)
				s.Agents[i].Revoked = now
				s.Agents[i].secret = ""
				s.record("Agent revoked", g.Name, a.ID, "")
				return nil, nil
			}
		}
		return nil, errMissing
	case "token":
		if q.Name == "" {
			return nil, errors.New("Enter a token name")
		}
		t := Token{identity.NewID(), q.Name, a.ID, now}
		s.Tokens = append(s.Tokens, t)
		s.record("Token created", t.Name, a.ID, "")
		return s.issue(t.ID, a.ID, nil), nil
	case "revoke":
		for _, t := range s.Tokens {
			if t.Account == a.ID && t.ID == q.ID {
				s.invalidate(t.ID)
			}
		}
		s.Tokens = slices.DeleteFunc(s.Tokens, func(t Token) bool { return t.ID == q.ID && t.Account == a.ID })
		s.record("Token revoked", q.ID, a.ID, "")
	case "reset":
		if !admin {
			return nil, errMissing
		}
		s.reset()
	default:
		return nil, errors.New("Unknown preview action")
	}
	return nil, nil
}
