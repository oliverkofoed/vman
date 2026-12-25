package server

import (
	"context"
	"crypto/tls"
	"errors"
	"log"
	"net"
	"net/http"
	"strconv"
	"time"
)

// Config preserves SSH-only launches unless Tailscale HTTPS is explicitly
// requested. The forward port is a browser origin, never a TCP listener.
type Config struct {
	Port             int
	Socket, Accounts string
	SSHPort          int
	TailscaleHTTPS   bool
	Direct           Direct
}

func (c Config) HTTPS() bool {
	return c.Socket == "" || c.TailscaleHTTPS
}

func (c Config) ForwardPort() int {
	if c.SSHPort != 0 {
		return c.SSHPort
	}
	if c.TailscaleHTTPS {
		return 14321
	}
	return c.Port
}

func (c Config) Validate() error {
	if c.Port < 1 || c.Port > 65535 || c.SSHPort < 0 || c.SSHPort > 65535 {
		return errors.New("dashboard ports must be between 1 and 65535")
	}
	if c.Socket == "" && (c.Accounts != "" || c.SSHPort != 0) {
		return errors.New("--ssh-accounts and --ssh-port require --ssh-socket")
	}
	if c.Direct.Enabled() && (c.Socket != "" || c.TailscaleHTTPS) {
		return errors.New("direct HTTPS cannot be combined with SSH or Tailscale HTTPS")
	}
	return nil
}

func (c Config) HTTPSAddress(ctx context.Context) (string, string, error) {
	if c.Direct.Enabled() {
		return c.Direct.Host, c.Direct.IP, c.Direct.Validate()
	}
	return self(ctx)
}

// Serve gives each transport its own HTTP server, origin checks and identity
// source. Both use the same controller and stop together on shutdown.
func (c Config) Serve(ctx context.Context, app Dashboard, external bool) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	results := make(chan error, 2)
	count := 0
	launch := func(https, retry bool) {
		count++
		go func() { results <- c.serveOne(ctx, app, https, retry) }()
	}
	if c.Socket != "" {
		launch(false, external)
	}
	if c.HTTPS() {
		// During system boot or in dual mode, a delayed Tailscale startup
		// should not block guest recovery or SSH access.
		launch(true, external || c.Socket != "")
	}
	err := <-results
	cancel()
	if count == 2 {
		<-results
	}
	return err
}

func (c Config) serveOne(ctx context.Context, app Dashboard, https, retry bool) error {
	for ctx.Err() == nil {
		srv := &http.Server{ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32768}
		var ln net.Listener
		var err error
		if https {
			ln, err = c.listenHTTPS(ctx, srv, app)
		} else {
			ln, err = ListenSSH(c.Socket, c.Accounts, c.ForwardPort(), srv, app)
			if err == nil {
				log.Printf("VMAN SSH dashboard via %s, forward to 127.0.0.1:%d", c.Socket, c.ForwardPort())
			}
		}
		if err != nil {
			if !retry {
				return err
			}
			log.Printf("dashboard not ready, retrying in 5s: %v", err)
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(5 * time.Second):
				continue
			}
		}
		stop := context.AfterFunc(ctx, func() { srv.Close() })
		defer stop()
		if https {
			err = srv.ServeTLS(ln, "", "")
		} else {
			err = srv.Serve(ln)
		}
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
	return nil
}

func (c Config) listenHTTPS(ctx context.Context, srv *http.Server, app Dashboard) (net.Listener, error) {
	host, ip, err := c.HTTPSAddress(ctx)
	if err != nil {
		return nil, err
	}
	site := net.JoinHostPort(host, strconv.Itoa(c.Port))
	if c.Port == 443 {
		site = host
	}
	addr := net.JoinHostPort(ip, strconv.Itoa(c.Port))
	var ln net.Listener
	if c.Direct.Enabled() {
		ln, err = c.Direct.Listen(app, srv, site, addr)
	} else {
		srv.Handler = app.Handler("https", site, Whois, false)
		srv.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS13, GetCertificate: func(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
			if hello.ServerName != host {
				return nil, errors.New("expected Tailscale DNS name")
			}
			data, err := LocalGet(hello.Context(), "cert/"+host+"?type=pair")
			if err != nil {
				return nil, err
			}
			cert, err := tls.X509KeyPair(data, data)
			return &cert, err
		}}
		ln, err = net.Listen("tcp4", addr)
	}
	if err == nil {
		log.Print("VMAN https://" + site)
	}
	return ln, err
}
