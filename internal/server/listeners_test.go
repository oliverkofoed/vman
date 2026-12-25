package server

import "testing"

func TestDashboardPorts(t *testing.T) {
	const socket = "/vman/dashboard.sock"
	for _, tc := range []struct {
		name    string
		config  Config
		https   bool
		forward int
	}{
		{"default", Config{Port: 8443}, true, 0},
		{"legacy SSH", Config{Socket: socket, Port: 15000}, false, 15000},
		{"both", Config{Socket: socket, Port: 8443, TailscaleHTTPS: true}, true, 14321},
		{"custom ports", Config{Socket: socket, Port: 9443, TailscaleHTTPS: true, SSHPort: 15001}, true, 15001},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := tc.config
			if err := c.Validate(); err != nil {
				t.Fatal(err)
			}
			if c.HTTPS() != tc.https || c.Socket != "" && c.ForwardPort() != tc.forward {
				t.Fatalf("HTTPS %v, forward %d", c.HTTPS(), c.ForwardPort())
			}
		})
	}
}

func TestInvalidDashboardOptions(t *testing.T) {
	direct := Direct{Host: "dashboard.example.com"}
	for _, c := range []Config{
		{Port: 0}, {Port: 8443, SSHPort: 14321}, {Port: 8443, Accounts: "alice=alice@example.com"},
		{Port: 8443, Socket: "/vman/dashboard.sock", SSHPort: 65536},
		{Port: 8443, Direct: direct, TailscaleHTTPS: true},
		{Port: 8443, Direct: direct, Socket: "/vman/dashboard.sock"},
	} {
		if c.Validate() == nil {
			t.Errorf("accepted %+v", c)
		}
	}
}
