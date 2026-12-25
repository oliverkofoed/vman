package manager

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"vman/internal/server"
	"vman/internal/storage"
)

func (s *Manager) liveAPI(w http.ResponseWriter, r *http.Request, identify func(*http.Request) string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	api := strings.HasPrefix(r.URL.Path, "/v1/vms")
	login := ""
	if !api {
		if r.Header.Get("X-VMAN") != "1" || r.Header.Get("Authorization") != "" {
			server.Reject(w, http.StatusForbidden, "Dashboard only")
			return
		}
		login = identify(r)
		if login == "" {
			server.Reject(w, http.StatusForbidden, "Dashboard sign-in required")
			return
		}
	}
	var q Action
	if r.URL.Path == "/v1/upload" && r.Method == "POST" {
		if !s.activeLogin(login) {
			server.Reject(w, http.StatusForbidden, "No active VMAN account for this login")
			return
		}
		if !s.acquireTransfer() {
			server.Reject(w, http.StatusTooManyRequests, "Too many uploads")
			return
		}
		http.NewResponseController(w).SetReadDeadline(time.Now().Add(15 * time.Minute))
		size := r.ContentLength
		if size < 0 {
			size = 8 << 30
		}
		s.Lock()
		headroom := s.diskFloor()
		spaceErr := s.checkSpace(size, "")
		if spaceErr == nil {
			s.live.transfers += size
		}
		s.Unlock()
		if spaceErr != nil {
			<-s.live.uploads
			server.Reject(w, http.StatusUnprocessableEntity, spaceErr.Error())
			return
		}
		release := func() { s.Lock(); s.live.transfers -= size; s.Unlock(); <-s.live.uploads }
		f, err := os.CreateTemp(s.live.dir+"/tmp", "upload-")
		if err != nil {
			release()
			server.Reject(w, http.StatusInternalServerError, "Upload unavailable")
			return
		}
		defer os.Remove(f.Name())
		_, err = io.Copy(storage.NewWriter(f, headroom), http.MaxBytesReader(w, r.Body, 8<<30))
		f.Close()
		release()
		if errors.Is(err, storage.ErrDiskPressure) {
			server.Reject(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		if err != nil {
			server.Reject(w, http.StatusBadRequest, "Upload failed or exceeds 8 GiB")
			return
		}
		q = Action{Op: "import", Name: r.URL.Query().Get("name"), Public: r.URL.Query().Get("public") == "true", SHA: r.URL.Query().Get("sha256"), upload: f.Name()}
	} else if r.Method == "POST" {
		http.NewResponseController(w).SetReadDeadline(time.Now().Add(20 * time.Second))
		b, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 65536))
		if e != nil {
			server.Reject(w, http.StatusBadRequest, "Invalid body")
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(b))
		if !api && (r.URL.Path != "/v1/action" && r.URL.Path != "/v1/terminal-ticket" || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") || json.Unmarshal(b, &q) != nil) {
			server.Reject(w, http.StatusBadRequest, "Invalid action")
			return
		}
	} else if !api && (r.Method != "GET" || r.URL.Path != "/v1/state" && r.URL.Path != "/v1/history" && r.URL.Path != "/v1/boot-log") {
		server.Reject(w, http.StatusNotFound, "Unknown endpoint")
		return
	}
	s.Lock()
	if !api {
		q.Actor = ""
		for _, a := range s.Accounts {
			if !a.Suspended && strings.EqualFold(a.Email, login) {
				q.Actor = a.ID
			}
		}
		if q.Actor == "" {
			s.Unlock()
			server.Reject(w, http.StatusForbidden, "No active VMAN account for this login")
			return
		}
		if r.URL.Path == "/v1/terminal-ticket" || r.URL.Path == "/v1/boot-log" {
			s.guestPage(w, r, q)
			return
		}
		if r.URL.Path == "/v1/history" {
			value, e := s.archived(q.Actor, r.URL.Query())
			s.Unlock()
			if e != nil {
				server.Reject(w, http.StatusBadRequest, e.Error())
				return
			}
			json.NewEncoder(w).Encode(value)
			return
		}
		if r.Method == "GET" {
			// SSH forwards use a Unix socket and must advertise the local
			// browser URL to agents even when HTTPS is also listening.
			view := s.view(q.Actor)
			if addr, ok := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr); ok && r.TLS != nil {
				view.Address = addr.IP.String()
			}
			data, e := json.Marshal(view)
			s.Unlock()
			if e != nil {
				server.Reject(w, http.StatusInternalServerError, "Cannot serialize state")
				return
			}
			w.Write(data)
			return
		}
	}
	if !api {
		if q.Op == "import" || q.Op == "snapshot" {
			if err := s.stage(&q); err != nil {
				s.Unlock()
				server.Reject(w, http.StatusUnprocessableEntity, err.Error())
				return
			}
			defer os.Remove(q.staged)
		}
		if q.Op == "cache" || q.Op == "update" {
			_, err := s.imageAction(q)
			if err == nil {
				err = s.save()
			}
			s.Unlock()
			if err != nil {
				server.Reject(w, http.StatusUnprocessableEntity, err.Error())
				return
			}
			w.Write([]byte("null"))
			return
		}
	}
	before, e := s.encode()
	if e != nil {
		s.Unlock()
		server.Reject(w, http.StatusInternalServerError, "Cannot serialize store")
		return
	}
	result := &apiResult{Code: 200, header: make(http.Header)}
	if api {
		s.vmAPI(result, r)
	} else {
		key := r.Header.Get("Idempotency-Key")
		if key != "" {
			key = "dashboard/" + q.Actor + "/" + key
			if q.Op != "create" {
				key = q.Op + "/" + q.ID + "/" + key
			}
		}
		var value any
		if old, ok := s.requests[key]; q.idempotent() && ok {
			value = old
		} else {
			value, e = s.apply(q)
			if e == nil && q.idempotent() && key != "" {
				s.requests[key] = value.(VM)
			}
		}
		if e != nil {
			server.Reject(result, 422, e.Error())
		} else {
			json.NewEncoder(result).Encode(value)
		}
	}
	if result.Code < 400 && r.Method != "GET" {
		s.pruneDNS()
		e = s.save()
	}
	if result.Code >= 400 || e != nil {
		if err := s.restore(before); err != nil {
			panic(err)
		}
		if result.Code < 400 {
			s.Unlock()
			server.Reject(w, http.StatusInternalServerError, "Unable to persist changes")
			return
		}
	}
	s.Unlock()
	w.WriteHeader(result.Code)
	w.Write(result.Body.Bytes())
}

// Buffer API output until its state change and idempotency record are durable.
type apiResult struct {
	Code   int
	Body   bytes.Buffer
	header http.Header
}

func (a *apiResult) Header() http.Header         { return a.header }
func (a *apiResult) WriteHeader(code int)        { a.Code = code }
func (a *apiResult) Write(b []byte) (int, error) { return a.Body.Write(b) }

func (s *Manager) dashboard() server.Dashboard {
	return server.Dashboard{
		Files: web, API: s.liveAPI, Terminal: s.terminal,
		Active:       s.activeLogin,
		OnDisconnect: func(fn func(string)) { s.Lock(); defer s.Unlock(); s.disconnect = fn },
	}
}

func (s *Manager) activeLogin(login string) bool {
	s.Lock()
	defer s.Unlock()
	return slices.ContainsFunc(s.Accounts, func(a Account) bool { return !a.Suspended && strings.EqualFold(a.Email, login) })
}
