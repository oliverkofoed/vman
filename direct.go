package main

import (
	"crypto/tls"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Direct dashboard mode uses ordinary TLS files and account login codes.
// Neither the HTTP server nor the login flow contacts a host Tailscale daemon.
type directConfig struct{ host, ip, cert, key, logins string }

func (d directConfig) enabled() bool { return d != (directConfig{}) }
func (d directConfig) certificate() (*tls.Certificate, error) {
	cert, err := tls.LoadX509KeyPair(d.cert, d.key)
	if err != nil {
		return nil, err
	}
	if err = cert.Leaf.VerifyHostname(d.host); err != nil {
		return nil, err
	}
	if now := time.Now(); now.Before(cert.Leaf.NotBefore) || !now.Before(cert.Leaf.NotAfter) {
		return nil, errors.New("dashboard certificate outside validity period")
	}
	return &cert, nil
}

func (d directConfig) validate() error {
	ip, err := netip.ParseAddr(d.ip)
	if !domain(d.host) || err != nil || !ip.Is4() || ip.IsUnspecified() || ip.IsMulticast() || !filepath.IsAbs(d.logins) {
		return errors.New("direct HTTPS requires --https-host, --https-ip, --cert, --key and an absolute --login-dir")
	}
	if _, err = d.certificate(); err != nil {
		return err
	}
	_, err = readLogins(d.logins)
	return err
}
func readLogins(dir string) (map[string]string, error) {
	entries, e := os.ReadDir(dir)
	if e != nil {
		return nil, e
	}
	codes := map[string]string{}
	for _, entry := range entries {
		login, found := strings.CutSuffix(entry.Name(), ".code")
		if !found {
			continue
		}
		info, e := entry.Info()
		if e != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || !strings.Contains(login, "@") || info.Size() > 128 {
			return nil, errors.New("invalid or unprotected dashboard login file")
		}
		data, e := os.ReadFile(filepath.Join(dir, entry.Name()))
		if e != nil {
			return nil, e
		}
		code := strings.TrimSpace(string(data))
		if !shaPattern.MatchString(code) || codes[digest(code)] != "" {
			return nil, errors.New("use a distinct random 32-byte hex code per login")
		}
		codes[digest(code)] = login
	}
	if len(codes) == 0 {
		return nil, errors.New("no dashboard login codes")
	}
	return codes, nil
}

type webSession struct {
	login, codeHash string
	expires         time.Time
}
type directAuth struct {
	dir      string
	mu       sync.Mutex
	sessions map[string]webSession
}

func (a *directAuth) login(r *http.Request) string {
	hash := digest(r.Header.Get("X-VMAN-Session"))
	a.mu.Lock()
	session, ok := a.sessions[hash]
	a.mu.Unlock()
	if !ok || !time.Now().Before(session.expires) {
		return ""
	}
	codes, e := readLogins(a.dir)
	if e != nil || codes[session.codeHash] != session.login {
		return ""
	}
	return session.login
}
func (a *directAuth) handler(s *Manager, site string) http.Handler {
	s.Lock()
	s.disconnect = func(login string) {
		a.mu.Lock()
		defer a.mu.Unlock()
		for k, v := range a.sessions {
			if strings.EqualFold(login, v.login) {
				delete(a.sessions, k)
			}
		}
	}
	s.Unlock()
	app := dashboardHandler(s, "https", site, a.login, false)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/v1/") {
			app.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		if r.Host != site || r.Header.Get("Origin") != "" && r.Header.Get("Origin") != "https://"+site {
			reject(w, 403, "Access denied")
			return
		}
		switch r.URL.Path {
		case "/v1/login", "/v1/logout":
			if r.Method != "POST" || r.Header.Get("X-VMAN") != "1" {
				reject(w, 403, "Access denied")
				return
			}
			if r.URL.Path == "/v1/logout" {
				a.mu.Lock()
				delete(a.sessions, digest(r.Header.Get("X-VMAN-Session")))
				a.mu.Unlock()
				w.WriteHeader(http.StatusNoContent)
				return
			}
			var input struct{ Code string }
			if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&input) != nil {
				reject(w, 400, "Invalid login request")
				return
			}
			codes, err := readLogins(a.dir)
			if err != nil {
				reject(w, 503, "Dashboard sign-in unavailable")
				return
			}
			hash := digest(strings.TrimSpace(input.Code))
			login := codes[hash]
			if login == "" {
				reject(w, 401, "Invalid sign-in code")
				return
			}
			s.Lock()
			known := false
			for _, account := range s.Accounts {
				if !account.Suspended && strings.EqualFold(account.Email, login) {
					known = true
					break
				}
			}
			s.Unlock()
			if !known {
				reject(w, 401, "Invalid sign-in code")
				return
			}
			token := randomSecret()
			a.mu.Lock()
			now := time.Now()
			for k, v := range a.sessions {
				if !now.Before(v.expires) {
					delete(a.sessions, k)
				}
			}
			a.sessions[digest(token)] = webSession{login, hash, now.Add(12 * time.Hour)}
			a.mu.Unlock()
			json.NewEncoder(w).Encode(map[string]string{"session": token})
			return
		}
		if r.URL.Path != "/v1/terminal" && !strings.HasPrefix(r.URL.Path, "/v1/vms") && r.Header.Get("X-VMAN-Session") == "" {
			reject(w, 401, "Sign in to VMAN")
			return
		}
		app.ServeHTTP(w, r)
	})
}
func (d directConfig) listen(s *Manager, srv *http.Server, site, addr string) (net.Listener, error) {
	auth := &directAuth{dir: d.logins, sessions: map[string]webSession{}}
	srv.Handler = auth.handler(s, site)
	srv.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS13, GetCertificate: func(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
		if !strings.EqualFold(hello.ServerName, d.host) {
			return nil, errors.New("unexpected server name")
		}
		return d.certificate()
	}}
	return net.Listen("tcp4", addr)
}
