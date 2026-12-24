package manager

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"vman/internal/identity"
	"vman/internal/server"
)

func (s *Manager) reset() {
	now := time.Now().Unix()
	s.requests = map[string]VM{}
	s.credentials = map[string]*access{}
	s.next = 30
	s.State = State{
		DiskLimits: defaultDiskLimits, Host: "atlas-01", Factor: 2, Reserve: Resources{4, 8, 128},
		Accounts: []Account{
			{"", false, dedicatedCPU, owner, "Oliver Kofoed", "oliver@example.com", "oliver.ts.net", []string{"MacBook Pro"}, []string{"atlas.example.com"}, [3]bool{}, Resources{96, 384, 6000}},
			{"", false, reservedCPU, "alex", "Alex Jensen", "alex@example.com", "alex.ts.net", []string{"Workstation"}, []string{"studio.example.com"}, [3]bool{true, true, true}, Resources{12, 64, 1000}},
		},
		Images: []Image{
			{"debian-stable", "Debian 13", "Debian", "13.2", "438 MB", true, "", "Catalog", []string{"13.1"}},
			{"ubuntu-lts", "Ubuntu 24.04 LTS", "Ubuntu", "24.04.3", "682 MB", true, "", "Catalog", nil},
			{"alpine", "Alpine Linux", "Alpine", "3.22", "89 MB", true, "", "Catalog", nil},
			{"fedora", "Fedora Server", "Fedora", "43", "724 MB", false, "", "Catalog", nil},
			{"devbox", "Devbox", "Debian", "1.0", "2.3 GB", true, owner, "VM snapshot", nil},
		},
		Routes: []Route{
			{"site", owner, "app.atlas.example.com", "/", []Target{{"vm-11", 8080}, {"vm-14", 8080}}},
			{"api", owner, "app.atlas.example.com", "/api", []Target{{"vm-12", 3000}}},
			{"studio", "alex", "studio.example.com", "/", []Target{{"vm-16", 8000}}},
		},
		Tokens: []Token{{"c7a290", "CI deployments", owner, now - 345600}},
	}
	for i, r := range []struct {
		name                         string
		image, cpu, ram, disk, hours int
	}{
		{"web-01", 1, 4, 16, 80, 293}, {"api-production", 0, 8, 32, 120, 204}, {"postgres-main", 0, 8, 64, 500, 451}, {"web-02", 1, 4, 16, 80, 293}, {"build-runner", 2, 4, 8, 64, 4}, {"design-studio", 1, 4, 16, 200, 73}, {"worker-01", 0, 8, 32, 96, 123}, {"redis-cache", 2, 2, 8, 32, 200}, {"dev-sandbox", 4, 4, 16, 128, 0}, {"media-server", 0, 6, 32, 500, 190}, {"ci-runner", 2, 2, 4, 60, 0}, {"analytics", 1, 8, 64, 1024, 322},
	} {
		account := owner
		if i == 5 || i == 9 {
			account = "alex"
		}
		started := now - int64(r.hours)*3600 - 935
		if r.hours == 0 {
			started = 0
		}
		v := VM{Runtime{}, "", fmt.Sprintf("vm-%d", 11+i), r.name, s.Images[r.image].ID, account, fmt.Sprintf("100.82.14.%d", 11+i), now - int64(r.hours+120)*3600, started, 0, Resources{r.cpu, r.ram, r.disk}}
		if i == 4 {
			v.Expires = now + 7200
		}
		s.VMs = append(s.VMs, v)
	}
	s.normalizeModes()
	for i, k := range []string{"Started", "Route published", "Stopped", "Rebooted", "Created", "Image cached", "Started", "Stopped", "Started"} {
		v := s.VMs[[]int{4, 1, 8, 0, 5, 7, 3, 10, 6}[i]]
		e := Event{now - int64([]int{15335, 16800, 24200, 28800, 347000, 372000, 410000, 601200, 810000}[i]), v.Account, k, v.Name, v.ID}
		if i == 1 {
			e.Subject = "app.atlas.example.com/api"
		}
		if i == 5 {
			e.Subject = "Alpine Linux"
		}
		s.Events = append(s.Events, e)
	}
}

func (s *Manager) expire() error {
	before := len(s.VMs)
	for _, v := range slices.Clone(s.VMs) {
		if v.Expires != 0 && v.Expires <= time.Now().Unix() {
			s.removeVM(v, "Expired")
		}
	}
	if before != len(s.VMs) {
		return s.saveInventory()
	}
	return nil
}

func (s *Manager) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if s.live != nil {
		s.liveAPI(w, r, server.Whois)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	s.Lock()
	defer s.Unlock()
	if err := s.expire(); err != nil {
		server.Reject(w, http.StatusInternalServerError, "Could not save expired machines")
		return
	}
	out := json.NewEncoder(w)
	if strings.HasPrefix(r.URL.Path, "/v1/vms") {
		s.vmAPI(w, r)
		return
	}
	if r.Header.Get("Authorization") != "" || r.Header.Get("X-VMAN-Preview") != "1" && r.Header.Get("X-VMAN") != "1" {
		server.Reject(w, http.StatusForbidden, "Dashboard only")
		return
	}
	if r.Method == "GET" {
		switch r.URL.Path {
		case "/v1/state":
			out.Encode(s.State)

		default:
			http.NotFound(w, r)
		}
		return
	}
	if r.Method != "POST" || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") || r.URL.Path != "/v1/action" {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}
	var q Action
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536)).Decode(&q); err != nil {
		http.Error(w, "Invalid JSON", http.StatusBadRequest)
		return
	}
	key := r.Header.Get("Idempotency-Key")

	if q.idempotent() && key != "" {
		key = q.Actor + "/" + q.Op + "/" + q.ID + "/" + key
		if v, ok := s.requests[key]; ok {
			out.Encode(v)
			return
		}
	}
	result, err := s.apply(q)
	if err != nil {
		w.WriteHeader(422)
		out.Encode(map[string]string{"error": err.Error()})
		return
	}
	if q.idempotent() && key != "" {
		s.requests[key] = result.(VM)
	}
	out.Encode(result)
}

func preview(dir string) {
	s := &Manager{}
	s.reset()

	if dir == "" {
		dir = os.Getenv("VMAN_MACHINES_DIR")
	}
	if err := s.openInventory(dir); err != nil {
		log.Fatal(err)
	}
	if s.inventory != nil {
		defer s.inventory.Close()
		log.Printf("Preview machine inventory: %s", dir)
	}
	mux := http.NewServeMux()
	mux.Handle("/v1/", s)
	d, _ := fs.Sub(web, "static/dist")
	mux.Handle("/", http.FileServer(http.FS(d)))
	port := os.Getenv("VMAN_PORT")
	if port == "" {
		port = "4321"
	}
	listener, err := net.Listen("tcp", "127.0.0.1:"+port)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("VMAN preview http://%s", listener.Addr())
	log.Fatal(http.Serve(listener, mux))
}

func (s *Manager) previewPower(q Action, i int, v VM, now int64) (any, error) {
	if q.Op == "delete" {
		s.removeVM(v, "Deleted")
		return nil, nil
	}
	if q.Op == "stop" {
		v.releaseCPU()
	} else {
		v.Started = now
		if err := s.place(&v); err != nil {
			return nil, err
		}
	}
	list := slices.Clone(s.VMs)
	list[i] = v
	if err := s.capacity(s.Accounts, list, s.Reserve, s.Factor); err != nil {
		return nil, err
	}
	s.VMs = list
	s.record(map[string]string{"start": "Started", "stop": "Stopped", "reboot": "Rebooted"}[q.Op], v.Name, v.Account, v.ID)
	return v, nil
}

func (s *Manager) previewImage(q Action, a *Account, admin bool) (any, error) {
	if q.Name == "" {
		return nil, errors.New("Name the image")
	}
	for _, m := range s.Images {
		if strings.EqualFold(q.Name, m.Name) {
			return nil, errors.New("Image name already taken")
		}
	}
	m := Image{identity.NewID(), q.Name, "Custom", "1.0", "950 MB", true, a.ID, "Import", nil}
	if q.Public && admin {
		m.Owner = ""
	}
	if q.Op == "snapshot" {
		ix := slices.IndexFunc(s.VMs, func(v VM) bool { return v.ID == q.ID && v.Account == a.ID })
		if ix < 0 {
			return nil, errMissing
		}
		m.Source = "VM snapshot"
		m.Size = "2.1 GB"
		for _, im := range s.Images {
			if im.ID == s.VMs[ix].Image {
				m.OS = im.OS
			}
		}
	}
	s.Images = append(s.Images, m)
	s.record("Image added", m.Name, a.ID, "")
	return nil, nil
}
