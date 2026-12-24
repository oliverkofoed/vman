package manager

import (
	"errors"
	"strings"
	"time"

	"vman/internal/identity"
)

// Grant is the non-secret portion of a delegated credential.
type Grant struct {
	ID      string `json:"id"`
	Account string `json:"account"`
	Name    string `json:"name"`
	Expires int64  `json:"expires"`
	Created int64  `json:"created"`
	Revoked int64  `json:"revoked,omitempty"`
	// Redisplay only to the authenticated owner. Never serialize it in State.
	secret   string
	Lifetime int  `json:"lifetime"`
	Count    int  `json:"count"`
	Clone    bool `json:"clone"`
	Resize   bool `json:"resize"`
	Power    bool `json:"power"`
	Delete   bool `json:"delete"`
	Resources
}

type access struct {
	id, account string
	grant       *Grant
	machines    map[string]bool
}

func (s *Manager) issue(id, account string, g *Grant) string {
	prefix := "vman_demo_"
	if s.live != nil {
		prefix = "vman_"
	}
	secret := prefix + id + "_" + identity.NewID() + identity.NewID() + identity.NewID() + identity.NewID()
	s.credentials[identity.Digest(secret)] = &access{id, account, g, map[string]bool{}}
	return secret
}

func (s *Manager) invalidate(id string) {
	for k, a := range s.credentials {
		if a.id == id {
			delete(s.credentials, k)
			s.refreshAccess(a.account)
		}
	}
}

func (s *Manager) newGrant(account string, g Grant) (any, error) {
	g.Name = strings.TrimSpace(g.Name)
	if g.Name == "" || g.Lifetime < 1 || g.Lifetime > 168 || g.Count < 1 || g.Count > 100 || g.CPU < 1 || g.CPU > 64 || g.RAM < 1 || g.RAM > 512 || g.Disk < 4 || g.Disk > 8192 {
		return nil, errors.New("Check agent name and resource limits")
	}
	g.ID = identity.NewID()
	g.Account = account
	now := time.Now().UTC()
	g.Created = now.Unix()
	g.Expires = now.AddDate(1, 0, 0).Unix()
	g.Revoked = 0
	g.secret = s.issue(g.ID, account, &g)
	s.Agents = append(s.Agents, g)
	s.record("Agent authorized", g.Name, account, "")
	return grantResponse(g), nil
}

func grantResponse(g Grant) map[string]any {
	return map[string]any{"secret": g.secret, "grant": g}
}

// Called under the manager lock so simultaneous first visits share a grant.
// A revoked or expired grant still counts as a previous visit.
func (s *Manager) openAgent(a *Account, id string) (any, error) {
	seen := false
	now := time.Now().Unix()
	for i := len(s.Agents) - 1; i >= 0; i-- {
		g := s.Agents[i]
		if g.Account != a.ID {
			continue
		}
		seen = true
		if (id == "" || g.ID == id) && g.Revoked == 0 && g.Expires > now {
			return grantResponse(g), nil
		}
	}
	if id != "" {
		return nil, errors.New("Agent token unavailable")
	}
	if seen {
		return nil, nil
	}
	return s.createAgent(a, "Default agent")
}

func (s *Manager) createAgent(a *Account, name string) (any, error) {
	return s.newGrant(a.ID, Grant{
		Name: name, Count: 2, Lifetime: 2, Power: true, Delete: true,
		Resources: Resources{min(a.CPU, 2), min(a.RAM, 4), min(a.Disk, 30)},
	})
}
