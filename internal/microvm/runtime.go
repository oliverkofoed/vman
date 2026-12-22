package microvm

import (
	"context"
	"net"
	"net/netip"
	"vman/internal/seed"
)

type Resolve func(string) (netip.Addr, Instance)
type Boot struct {
	Resolve       Resolve
	Base, Disk    string
	CPU, RAM, UID int
	Seed          seed.Config
	CPUs, Pins    []int
}
type Instance interface {
	UDP(int) (net.Conn, error)
	Stop() error
	Done() <-chan struct{}
	Report() (seed.Report, error)
	Dial(context.Context, int) (net.Conn, error)
}

var blocked = []string{"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12", "192.0.0.0/24", "192.0.2.0/24", "192.168.0.0/16", "192.88.99.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "224.0.0.0/3", "168.63.129.16/32"}

func Public(a netip.Addr) bool {
	a = a.Unmap()
	if !a.Is4() || !a.IsGlobalUnicast() {
		return false
	}
	for _, p := range blocked {
		if netip.MustParsePrefix(p).Contains(a) {
			return false
		}
	}
	local, e := net.InterfaceAddrs()
	if e != nil {
		return false
	}
	for _, p := range local {
		if n, e := netip.ParsePrefix(p.String()); e == nil && n.Contains(a) {
			return false
		}
	}
	return true
}
