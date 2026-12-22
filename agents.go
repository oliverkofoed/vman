package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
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

func digest(key string) string { s := sha256.Sum256([]byte(key)); return fmt.Sprintf("%x", s[:]) }
func (s *Manager) issue(id, account string, g *Grant) string {
	prefix := "vman_demo_"
	if s.live != nil {
		prefix = "vman_"
	}
	secret := prefix + id + "_" + makeID() + makeID() + makeID() + makeID()
	s.credentials[digest(secret)] = &access{id, account, g, map[string]bool{}}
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
	g.ID = makeID()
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
func reject(w http.ResponseWriter, status int, reason string) {
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"error": reason})
}

func (s *Manager) vmAPI(w http.ResponseWriter, r *http.Request) {
	secret, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	a := s.credentials[digest(secret)]
	if !ok || a == nil || s.suspended(a.account) || a.grant != nil && a.grant.Expires <= time.Now().Unix() {
		reject(w, 401, "Missing, expired or revoked token")
		return
	}
	g := a.grant
	list := []VM{}
	var current *VM
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(parts) < 2 || parts[1] != "vms" {
		reject(w, 404, "Unknown endpoint")
		return
	}
	for i, v := range s.VMs {
		if v.Account == a.account && (g == nil || a.machines[v.ID]) {
			list = append(list, v)
			if len(parts) > 2 && parts[2] == v.ID {
				current = &s.VMs[i]
			}
		}
	}
	out := json.NewEncoder(w)
	if len(parts) > 2 && current == nil {
		reject(w, 404, "VM not found")
		return
	}
	if r.Method == "GET" && len(parts) <= 3 {
		if current != nil {
			out.Encode(current)
		} else {
			out.Encode(list)
		}
		return
	}
	var q Action
	key := ""
	switch {
	case r.Method == "POST" && (len(parts) == 2 || len(parts) == 4 && (parts[3] == "clone" || parts[3] == "resize")):
		if e := json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536)).Decode(&q); e != nil {
			reject(w, 400, "Invalid VM request")
			return
		}
		q.Op = "create"
		if current != nil {
			q.Op = parts[3]
			q.ID = current.ID
			q.Image = current.Image
			if g != nil && (q.Op == "clone" && !g.Clone || q.Op == "resize" && !g.Resize) {
				reject(w, 403, "Permission required")
				return
			}
			if q.CPU == 0 {
				q.CPU = current.CPU
			}
			if q.RAM == 0 {
				q.RAM = current.RAM
			}
			if q.Disk == 0 {
				q.Disk = current.Disk
			}
		}
		if k := r.Header.Get("Idempotency-Key"); k != "" {
			key = "api/" + a.id + "/" + k
			if current != nil {
				key = "op/" + q.Op + "/" + current.ID + "/" + key
			}
			if v, ok := s.requests[key]; ok {
				out.Encode(v)
				return
			}
		}
		if g != nil {
			if q.Op != "resize" && len(list) >= g.Count || q.CPU > g.CPU || q.RAM > g.RAM || q.Disk > g.Disk {
				reject(w, 403, "Agent VM limit exceeded")
				return
			}
			if q.Op == "resize" {
				break
			}
			limit := time.Duration(g.Lifetime) * time.Hour
			if q.TTL == "" {
				q.TTL = limit.String()
			}
			ttl, err := time.ParseDuration(q.TTL)
			if err != nil || ttl <= 0 || ttl > limit {
				reject(w, 403, "Agent VM lifetime exceeded")
				return
			}
			if !slices.ContainsFunc(s.Images, func(m Image) bool { return m.ID == q.Image && m.Source == "Catalog" }) {
				reject(w, 403, "Use a catalog image")
				return
			}
		}
	case r.Method == "POST" && len(parts) == 4 && (parts[3] == "cpu-mode" || parts[3] == "restart-policy"):
		if g != nil && !g.Power {
			reject(w, 403, "Power controls disabled")
			return
		}
		var payload struct {
			Restart string `json:"restartPolicy"`
			CPUMode string `json:"cpuMode"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536)).Decode(&payload) != nil {
			reject(w, 400, "Invalid CPU mode request")
			return
		}
		q = Action{Op: parts[3], Restart: payload.Restart, ID: current.ID, CPUMode: payload.CPUMode}
	case r.Method == "POST" && len(parts) == 4 && slices.Contains([]string{"start", "stop", "reboot"}, parts[3]):
		if g != nil && !g.Power {
			reject(w, 403, "Power controls disabled")
			return
		}
		q.Op = parts[3]
		q.ID = current.ID
	case r.Method == "DELETE" && len(parts) == 3:
		if g != nil && !g.Delete {
			reject(w, 403, "Deletion disabled")
			return
		}
		q.Op = "delete"
		q.ID = current.ID
	default:
		reject(w, 405, "Unsupported action")
		return
	}
	q.Actor = a.account
	q.issuer = a.id
	result, err := s.apply(q)
	if err != nil {
		reject(w, 422, err.Error())
		return
	}
	if q.idempotent() {
		v := result.(VM)
		if q.Op != "resize" {
			a.machines[v.ID] = true
		}
		if key != "" {
			s.requests[key] = v
		}
		if q.Op != "resize" {
			w.WriteHeader(http.StatusCreated)
		}
	}
	out.Encode(result)
}
