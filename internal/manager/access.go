package manager

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"slices"
	"time"

	"vman/internal/seed"
)

type keyGrant struct{ Key, Name, Issuer string }

// The original owner is identified by the existing store, including stores
// created before roles were added. Never derive authority from a submitted role.
func (s *Manager) isOwner(id string) bool {
	return s.live == nil && id == owner || s.live != nil && id == liveOwner
}

func (s *Manager) isAdmin(id string) bool {
	return slices.ContainsFunc(s.Accounts, func(a Account) bool {
		return a.ID == id && !a.Suspended && (s.isOwner(id) || a.Role == "admin")
	})
}

func (s *Manager) suspended(id string) bool {
	return slices.ContainsFunc(s.Accounts, func(a Account) bool { return a.ID == id && a.Suspended })
}

func (s *Manager) suspend(q Action, admin bool) (any, error) {
	if !admin || q.Enabled == nil || q.ID == q.Actor || s.isOwner(q.ID) {
		return nil, errors.New("you cannot change suspension for this account")
	}
	for i := range s.Accounts {
		a := &s.Accounts[i]
		if a.ID != q.ID {
			continue
		}
		a.Suspended = *q.Enabled
		if a.Suspended {
			if s.disconnect != nil {
				s.disconnect(a.Email)
			}
			for i := range s.Agents {
				g := &s.Agents[i]
				if g.Account == a.ID && g.Revoked == 0 {
					g.Revoked = time.Now().Unix()
					g.secret = ""
				}
			}
			for k, x := range s.credentials {
				if x.account == a.ID {
					delete(s.credentials, k)
				}
			}
			s.Tokens = slices.DeleteFunc(s.Tokens, func(t Token) bool { return t.Account == a.ID })
			s.record("Account suspended", a.Name, a.ID, "")
		} else {
			s.record("Account resumed", a.Name, a.ID, "")
		}
		s.refreshAccess(a.ID)
		return nil, nil
	}
	return nil, errors.New("account not found")
}

func (s *Manager) refreshAccess(account string) {
	if s.live == nil {
		return
	}
	for _, v := range s.VMs {
		if v.Account == account {
			s.reconcileKeys(v, s.live.Plans[v.ID])
		}
	}
}

func (s *Manager) withdrawKey(account, name, key string) {
	for _, v := range s.VMs {
		if v.Account != account {
			continue
		}
		p := s.live.Plans[v.ID]
		s.reconcileKeys(v, p)
		p.KeyGrants = slices.DeleteFunc(p.KeyGrants, func(g keyGrant) bool { return g.Name == name && g.Key == key })
		s.reconcileKeys(v, p)
	}
}

func keyRevision(keys []string) string { return seed.Revision(keys) }
func (s *Manager) reconcileKeys(v VM, p *plan) {
	if p == nil {
		return
	}
	if p.KeyGrants == nil {
		p.KeyGrants = []keyGrant{}
		for _, k := range p.Keys {
			matched := false
			for name, key := range s.profile(v.Account).Keys {
				if k == key {
					p.KeyGrants = append(p.KeyGrants, keyGrant{Key: k, Name: name})
					matched = true
				}
			}
			if !matched {
				g := keyGrant{Key: k}
				for _, a := range s.credentials {
					if a.account == v.Account && a.machines[v.ID] {
						g.Issuer = a.id
						break
					}
				}
				p.KeyGrants = append(p.KeyGrants, g)
			}
		}
	}
	now := time.Now().Unix()
	p.KeyGrants = slices.DeleteFunc(p.KeyGrants, func(g keyGrant) bool {
		if g.Issuer == "" {
			return false
		}
		for _, a := range s.credentials {
			if a.id == g.Issuer && a.account == v.Account && (a.grant == nil || a.grant.Revoked == 0 && a.grant.Expires > now) {
				return false
			}
		}
		return true
	})
	keys := []string{}
	if !s.suspended(v.Account) {
		for _, g := range p.KeyGrants {
			keys = append(keys, g.Key)
		}
	}
	slices.Sort(keys)
	keys = slices.Compact(keys)
	if !slices.Equal(keys, p.Keys) && v.GuestVersion >= 2 {
		s.find(v.ID).KeyStatus = "pending"
	}
	p.Keys = keys
}

type guestService interface {
	Service(context.Context) (net.Conn, string, error)
}

func service(m any) (net.Conn, string, error) {
	x, ok := m.(guestService)
	if !ok {
		return nil, "", errors.New("guest service unavailable")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	return x.Service(ctx)
}

func pushKeys(m any, keys []string) error {
	c, secret, e := service(m)
	if e != nil {
		return e
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(5 * time.Second))
	b, _ := json.Marshal(keys)
	req, _ := http.NewRequest("POST", "http://guest/keys", bytes.NewReader(b))
	req.Header.Set("Authorization", "Bearer "+secret)
	if e = req.Write(c); e != nil {
		return e
	}
	res, e := http.ReadResponse(bufio.NewReader(c), req)
	if e != nil {
		return e
	}
	defer res.Body.Close()
	ack, e := io.ReadAll(io.LimitReader(res.Body, 128))
	if e != nil || res.StatusCode != 200 || string(ack) != seed.Revision(keys) {
		return errors.New("guest did not acknowledge key update")
	}
	return nil
}
