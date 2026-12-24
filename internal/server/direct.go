package server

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

	"vman/internal/identity"
)

// Direct dashboard mode uses ordinary TLS files and account login codes.
// Neither the HTTP server nor the login flow contacts a host Tailscale daemon.
type Direct struct{ Host, IP, Cert, Key, Logins string }

func (d Direct) Enabled() bool { return d != (Direct{}) }
func (d Direct) certificate() (*tls.Certificate, error) {
	cert, err := tls.LoadX509KeyPair(d.Cert, d.Key)
	if err != nil {
		return nil, err
	}
	if err = cert.Leaf.VerifyHostname(d.Host); err != nil {
		return nil, err
	}
	if now := time.Now(); now.Before(cert.Leaf.NotBefore) || !now.Before(cert.Leaf.NotAfter) {
		return nil, errors.New("dashboard certificate outside validity period")
	}
	return &cert, nil
}

func (d Direct) Validate() error {
	ip, err := netip.ParseAddr(d.IP)
	if !identity.Domain(d.Host) || err != nil || !ip.Is4() || ip.IsUnspecified() || ip.IsMulticast() || !filepath.IsAbs(d.Logins) {
		return errors.New("direct HTTPS requires --https-host, --https-ip, --cert, --key and an absolute --login-dir")
	}
	if _, err = d.certificate(); err != nil {
		return err
	}
	_, err = readLogins(d.Logins)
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
		if !identity.HexDigest.MatchString(code) || codes[identity.Digest(code)] != "" {
			return nil, errors.New("use a distinct random 32-byte hex code per login")
		}
		codes[identity.Digest(code)] = login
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
	hash := identity.Digest(r.Header.Get("X-VMAN-Session"))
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

func (s Dashboard) DirectHandler(dir, site string) http.Handler {
	a := &directAuth{dir: dir, sessions: map[string]webSession{}}
	s.OnDisconnect(func(login string) {
		a.mu.Lock()
		defer a.mu.Unlock()
		for k, v := range a.sessions {
			if strings.EqualFold(login, v.login) {
				delete(a.sessions, k)
			}
		}
	})
	app := s.Handler("https", site, a.login, false)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/v1/") {
			app.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		if r.Host != site || r.Header.Get("Origin") != "" && r.Header.Get("Origin") != "https://"+site {
			Reject(w, http.StatusForbidden, "Access denied")
			return
		}
		switch r.URL.Path {
		case "/v1/login", "/v1/logout":
			if r.Method != "POST" || r.Header.Get("X-VMAN") != "1" {
				Reject(w, http.StatusForbidden, "Access denied")
				return
			}
			if r.URL.Path == "/v1/logout" {
				a.mu.Lock()
				delete(a.sessions, identity.Digest(r.Header.Get("X-VMAN-Session")))
				a.mu.Unlock()
				w.WriteHeader(http.StatusNoContent)
				return
			}
			var input struct{ Code string }
			if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&input) != nil {
				Reject(w, http.StatusBadRequest, "Invalid login request")
				return
			}
			codes, err := readLogins(a.dir)
			if err != nil {
				Reject(w, http.StatusServiceUnavailable, "Dashboard sign-in unavailable")
				return
			}
			hash := identity.Digest(strings.TrimSpace(input.Code))
			login := codes[hash]
			if login == "" {
				Reject(w, http.StatusUnauthorized, "Invalid sign-in code")
				return
			}
			if !s.Active(login) {
				Reject(w, http.StatusUnauthorized, "Invalid sign-in code")
				return
			}
			token := identity.NewSecret()
			a.mu.Lock()
			now := time.Now()
			for k, v := range a.sessions {
				if !now.Before(v.expires) {
					delete(a.sessions, k)
				}
			}
			a.sessions[identity.Digest(token)] = webSession{login, hash, now.Add(12 * time.Hour)}
			a.mu.Unlock()
			json.NewEncoder(w).Encode(map[string]string{"session": token})
			return
		}
		if r.URL.Path != "/v1/terminal" && !strings.HasPrefix(r.URL.Path, "/v1/vms") && r.Header.Get("X-VMAN-Session") == "" {
			Reject(w, http.StatusUnauthorized, "Sign in to VMAN")
			return
		}
		app.ServeHTTP(w, r)
	})
}

func (d Direct) Listen(s Dashboard, srv *http.Server, site, addr string) (net.Listener, error) {

	srv.Handler = s.DirectHandler(d.Logins, site)
	srv.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS13, GetCertificate: func(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
		if !strings.EqualFold(hello.ServerName, d.Host) {
			return nil, errors.New("unexpected server name")
		}
		return d.certificate()
	}}
	return net.Listen("tcp4", addr)
}
