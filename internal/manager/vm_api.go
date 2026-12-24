package manager

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"vman/internal/identity"
	"vman/internal/server"
)

func (s *Manager) vmAPI(w http.ResponseWriter, r *http.Request) {
	secret, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	a := s.credentials[identity.Digest(secret)]
	if !ok || a == nil || s.suspended(a.account) || a.grant != nil && a.grant.Expires <= time.Now().Unix() {
		server.Reject(w, http.StatusUnauthorized, "Missing, expired or revoked token")
		return
	}
	g := a.grant
	list := []VM{}
	var current *VM
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(parts) < 2 || parts[1] != "vms" {
		server.Reject(w, http.StatusNotFound, "Unknown endpoint")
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
		server.Reject(w, http.StatusNotFound, "VM not found")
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
			server.Reject(w, http.StatusBadRequest, "Invalid VM request")
			return
		}
		q.Op = "create"
		if current != nil {
			q.Op = parts[3]
			q.ID = current.ID
			q.Image = current.Image
			if g != nil && (q.Op == "clone" && !g.Clone || q.Op == "resize" && !g.Resize) {
				server.Reject(w, http.StatusForbidden, "Permission required")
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
				server.Reject(w, http.StatusForbidden, "Agent VM limit exceeded")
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
				server.Reject(w, http.StatusForbidden, "Agent VM lifetime exceeded")
				return
			}
			if !slices.ContainsFunc(s.Images, func(m Image) bool { return m.ID == q.Image && m.Source == "Catalog" }) {
				server.Reject(w, http.StatusForbidden, "Use a catalog image")
				return
			}
		}
	case r.Method == "POST" && len(parts) == 4 && (parts[3] == "cpu-mode" || parts[3] == "restart-policy"):
		if g != nil && !g.Power {
			server.Reject(w, http.StatusForbidden, "Power controls disabled")
			return
		}
		var payload struct {
			Restart string `json:"restartPolicy"`
			CPUMode string `json:"cpuMode"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536)).Decode(&payload) != nil {
			server.Reject(w, http.StatusBadRequest, "Invalid CPU mode request")
			return
		}
		q = Action{Op: parts[3], Restart: payload.Restart, ID: current.ID, CPUMode: payload.CPUMode}
	case r.Method == "POST" && len(parts) == 4 && slices.Contains([]string{"start", "stop", "reboot"}, parts[3]):
		if g != nil && !g.Power {
			server.Reject(w, http.StatusForbidden, "Power controls disabled")
			return
		}
		q.Op = parts[3]
		q.ID = current.ID
	case r.Method == "DELETE" && len(parts) == 3:
		if g != nil && !g.Delete {
			server.Reject(w, http.StatusForbidden, "Deletion disabled")
			return
		}
		q.Op = "delete"
		q.ID = current.ID
	default:
		server.Reject(w, http.StatusMethodNotAllowed, "Unsupported action")
		return
	}
	q.Actor = a.account
	q.issuer = a.id
	result, err := s.apply(q)
	if err != nil {
		server.Reject(w, http.StatusUnprocessableEntity, err.Error())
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
