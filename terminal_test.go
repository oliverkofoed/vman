package main

import (
	"context"
	"encoding/json"
	"github.com/gorilla/websocket"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
	"vman/internal/microvm"
)

type shellStub struct {
	microvm.Instance
	addr string
}

func (g *shellStub) Service(ctx context.Context) (net.Conn, string, error) {
	c, e := (&net.Dialer{}).DialContext(ctx, "tcp", g.addr)
	return c, "private", e
}
func TestTerminalSessions(t *testing.T) {
	s := testManager(t)
	defer s.stopTerminals()
	closed := make(chan struct{}, 1)
	guest := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer private" {
			http.Error(w, "denied", 403)
			return
		}
		u := websocket.Upgrader{}
		ws, e := u.Upgrade(w, r, nil)
		if e != nil {
			return
		}
		defer ws.Close()
		ws.WriteMessage(websocket.BinaryMessage, []byte("shell ready"))
		ws.ReadMessage()
		closed <- struct{}{}
	}))
	defer guest.Close()
	v := VM{ID: "vm-shell", Account: liveOwner, Runtime: Runtime{Phase: "running", GuestVersion: 2}}
	s.VMs = []VM{v}
	s.live.running[v.ID] = &shellStub{addr: guest.Listener.Addr().String()}
	codes := t.TempDir()
	code := randomSecret()
	if e := os.WriteFile(codes+"/"+testOwner+".code", []byte(code), 0600); e != nil {
		t.Fatal(e)
	}
	auth := &directAuth{dir: codes, sessions: map[string]webSession{}}
	token := randomSecret()
	auth.sessions[digest(token)] = webSession{testOwner, digest(code), time.Now().Add(time.Hour)}
	app := httptest.NewUnstartedServer(nil)
	site := app.Listener.Addr().String()
	origin := "https://" + site
	app.Config.Handler = auth.handler(s, site)
	app.Start()
	defer app.Close()
	post := func(path string) string {
		req, _ := http.NewRequest("POST", app.URL+"/v1/"+path, strings.NewReader(`{"id":"vm-shell"}`))
		req.Header.Set("X-VMAN", "1")
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-VMAN-Session", token)
		res, e := app.Client().Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer res.Body.Close()
		if res.StatusCode >= 300 {
			t.Fatal(res.Status)
		}
		var str string
		json.NewDecoder(res.Body).Decode(&str)
		return str
	}
	dial := func(origin string) (*websocket.Conn, *http.Response, error) {
		return websocket.DefaultDialer.Dial("ws://"+site+"/v1/terminal", http.Header{"Origin": {origin}})
	}
	if _, resp, err := dial("https://other.invalid"); err == nil || resp == nil || resp.StatusCode != 403 {
		t.Fatal("cross-origin connection accepted")
	}
	ticket := post("terminal-ticket")
	connect := func(key, session string) *websocket.Conn {
		ws, _, e := dial(origin)
		if e != nil {
			t.Fatal(e)
		}
		ws.SetReadDeadline(time.Now().Add(6 * time.Second))
		ws.WriteJSON(map[string]string{"ticket": key, "session": session})
		return ws
	}
	first := connect(ticket, token)
	defer first.Close()
	if _, msg, e := first.ReadMessage(); e != nil || string(msg) != "shell ready" {
		t.Fatal("valid session", e)
	}
	for _, ws := range []*websocket.Conn{connect(ticket, token), connect(post("terminal-ticket"), "wrong")} {
		if _, _, e := ws.ReadMessage(); e == nil {
			t.Fatal("accepted replay or mismatched session")
		}
		ws.Close()
	}
	post("logout")
	if _, _, e := first.ReadMessage(); e == nil {
		t.Fatal("logout did not end session")
	}
	select {
	case <-closed:
	case <-time.After(3 * time.Second):
		t.Fatal("guest session orphaned")
	}
}
