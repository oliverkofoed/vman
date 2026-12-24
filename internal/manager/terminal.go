package manager

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"

	"vman/internal/identity"
	"vman/internal/server"
)

type ticket struct {
	Account, VM, Session string
	Until                time.Time
}

type terminalState struct {
	clients map[*websocket.Conn]bool
	closing bool
	wg      sync.WaitGroup
	tickets map[string]ticket
	count   map[string]int
}

func (s *Manager) guestPage(w http.ResponseWriter, r *http.Request, q Action) {
	defer s.Unlock()
	id := q.ID
	if r.Method == "GET" {
		id = r.URL.Query().Get("id")
	}
	v := s.find(id)
	if v == nil || v.Account != q.Actor {
		server.Reject(w, http.StatusNotFound, "VM not found")
		return
	}
	if r.URL.Path == "/v1/boot-log" {
		f, e := os.Open(s.live.dir + "/" + id + ".log")
		if e != nil {
			server.Reject(w, http.StatusNotFound, "No boot log available")
			return
		}
		defer f.Close()
		if _, e = f.Seek(-32768, io.SeekEnd); e != nil {
			f.Seek(0, 0)
		}
		b, _ := io.ReadAll(io.LimitReader(f, 32768))
		json.NewEncoder(w).Encode(string(b))
		return
	}
	if v.Phase != "running" || v.GuestVersion < 2 {
		server.Reject(w, 409, "Terminal needs a running VMAN v2 guest")
		return
	}
	t := &s.terminals
	if t.tickets == nil {
		t.tickets = map[string]ticket{}
		t.count = map[string]int{}
	}
	for k, x := range t.tickets {
		if time.Now().After(x.Until) {
			delete(t.tickets, k)
		}
	}
	if len(t.tickets) >= 128 || t.count[q.Actor] >= 4 {
		server.Reject(w, http.StatusTooManyRequests, "Too many terminals")
		return
	}
	key := identity.NewSecret()
	t.tickets[key] = ticket{q.Actor, id, identity.Digest(r.Header.Get("X-VMAN-Session")), time.Now().Add(20 * time.Second)}
	json.NewEncoder(w).Encode(key)
}

func (s *Manager) terminal(w http.ResponseWriter, r *http.Request, identify func(*http.Request) string) {
	if r.Header.Get("Origin") == "" || r.Header.Get("Authorization") != "" {
		http.Error(w, "denied", http.StatusForbidden)
		return
	}
	u := websocket.Upgrader{HandshakeTimeout: 5 * time.Second}
	ws, e := u.Upgrade(w, r, nil)
	if e != nil {
		return
	}
	defer ws.Close()
	ws.SetReadLimit(2048)
	ws.SetReadDeadline(time.Now().Add(5 * time.Second))
	var input struct{ Ticket, Session string }
	if ws.ReadJSON(&input) != nil {
		return
	}
	ws.SetReadDeadline(time.Time{})
	ws.SetReadLimit(65536)
	r.Header.Set("X-VMAN-Session", input.Session)
	login := identify(r)
	s.Lock()
	state := &s.terminals
	x, ok := state.tickets[input.Ticket]
	delete(state.tickets, input.Ticket)
	valid := func() bool {
		v := s.find(x.VM)
		if v == nil || v.Account != x.Account || v.Phase != "running" {
			return false
		}
		for _, a := range s.Accounts {
			if a.ID == x.Account && !a.Suspended && strings.EqualFold(login, a.Email) {
				return true
			}
		}
		return false
	}
	if state.closing || !ok || time.Now().After(x.Until) || identity.Digest(input.Session) != x.Session || login == "" || !valid() || state.count[x.Account] >= 4 {
		s.Unlock()
		return
	}
	m := s.live.running[x.VM]
	if state.clients == nil {
		state.clients = map[*websocket.Conn]bool{}
	}
	state.clients[ws] = true
	state.wg.Add(1)
	defer state.wg.Done()
	state.count[x.Account]++
	audit := func(event string) {
		s.record(event, x.VM, x.Account, x.VM)
		if s.live.db != nil {
			s.checkpoint()
		}
	}
	audit("Terminal connected")
	s.Unlock()
	defer func() {
		s.Lock()
		delete(state.clients, ws)
		state.count[x.Account]--
		audit("Terminal disconnected")
		s.Unlock()
	}()
	c, secret, e := service(m)
	if e != nil {
		return
	}
	defer c.Close()
	d := websocket.Dialer{HandshakeTimeout: 5 * time.Second, NetDialContext: func(context.Context, string, string) (net.Conn, error) { return c, nil }}
	guest, _, e := d.Dial("ws://guest/terminal", http.Header{"Authorization": {"Bearer " + secret}})
	if e != nil {
		return
	}
	defer guest.Close()
	guest.SetReadLimit(65536)
	var last atomic.Int64
	last.Store(time.Now().Unix())
	done := make(chan struct{}, 2)
	pump := func(src, dst *websocket.Conn, user bool) {
		defer func() { done <- struct{}{} }()
		start := time.Now()
		bytes, frames := 0, 0
		for {
			t, b, e := src.ReadMessage()
			if e != nil {
				return
			}
			if time.Since(start) >= time.Second {
				bytes = 0
				frames = 0
				start = time.Now()
			}
			frames++
			bytes += len(b)
			if bytes > 4<<20 || frames > 2000 {
				return
			}
			if user {
				last.Store(time.Now().Unix())
			}
			dst.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if dst.WriteMessage(t, b) != nil {
				return
			}
		}
	}
	go pump(ws, guest, true)
	go pump(guest, ws, false)
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-done:
			return
		case <-tick.C:
			s.Lock()
			live := valid() && s.live.running[x.VM] == m
			s.Unlock()
			if !live || time.Now().Unix()-last.Load() > 900 || identify(r) != login {
				ws.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(1008, "Session ended"), time.Now().Add(time.Second))
				return
			}
		}
	}
}

// HTTP Server.Close leaves upgraded connections open. Drain them before
// closing the audit store, including sessions started during shutdown.
func (s *Manager) stopTerminals() {
	s.Lock()
	s.terminals.closing = true
	for c := range s.terminals.clients {
		c.Close()
	}
	s.Unlock()
	s.terminals.wg.Wait()
}
