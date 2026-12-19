package microvm

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"runtime"
	"time"

	"golang.org/x/sys/unix"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/link/fdbased"
	"gvisor.dev/gvisor/pkg/tcpip/network/arp"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
	"gvisor.dev/gvisor/pkg/tcpip/transport/udp"
	"gvisor.dev/gvisor/pkg/waiter"
)

// Each TAP lives alone in an anonymous namespace. The host kernel never routes
// guest packets. Only the packet socket and VM hold the namespace open.
func tap(uid int) (*os.File, int, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	orig, e := os.Open("/proc/thread-self/ns/net")
	if e != nil {
		return nil, -1, e
	}
	defer orig.Close()
	if e = unix.Unshare(unix.CLONE_NEWNET); e != nil {
		return nil, -1, e
	}
	defer func() {
		if err := unix.Setns(int(orig.Fd()), unix.CLONE_NEWNET); err != nil {
			panic(err)
		}
	}()
	for _, args := range [][]string{{"tuntap", "add", "dev", "tap0", "mode", "tap", "user", fmt.Sprint(uid)}, {"link", "set", "tap0", "up"}} {
		if b, e := exec.Command("ip", args...).CombinedOutput(); e != nil {
			return nil, -1, fmt.Errorf("tap setup: %w %s", e, b)
		}
	}
	iface, e := net.InterfaceByName("tap0")
	if e != nil {
		return nil, -1, e
	}
	ns, e := os.Open("/proc/thread-self/ns/net")
	if e != nil {
		return nil, -1, e
	}
	const all = unix.ETH_P_ALL << 8
	fd, e := unix.Socket(unix.AF_PACKET, unix.SOCK_RAW|unix.SOCK_CLOEXEC, all)
	if e == nil {
		e = unix.Bind(fd, &unix.SockaddrLinklayer{Protocol: all, Ifindex: iface.Index})
	}
	if e != nil {
		ns.Close()
		unix.Close(fd)
		return nil, -1, e
	}
	return ns, fd, nil
}

type network struct {
	s      *stack.Stack
	fd     int
	cancel context.CancelFunc
}

func (n *network) close() { n.cancel(); n.s.RemoveNIC(1); n.s.Close(); unix.Close(n.fd) }

var guest = tcpip.AddrFrom4([4]byte{192, 0, 2, 2})

func (n *network) dial(ctx context.Context, port int) (net.Conn, error) {
	return gonet.DialContextTCP(ctx, n.s, tcpip.FullAddress{NIC: 1, Addr: guest, Port: uint16(port)}, ipv4.ProtocolNumber)
}
func gateway(fd int, resolve Resolve) (*network, error) {
	ctx, cancel := context.WithCancel(context.Background())
	s := stack.New(stack.Options{NetworkProtocols: []stack.NetworkProtocolFactory{ipv4.NewProtocol, arp.NewProtocol}, TransportProtocols: []stack.TransportProtocolFactory{tcp.NewProtocol, udp.NewProtocol}})
	n := &network{s, fd, cancel}
	fail := func(e error) (*network, error) { n.close(); return nil, e }
	ep, e := fdbased.New(&fdbased.Options{FDs: []int{fd}, MTU: 1500, EthernetHeader: true, Address: "\x02\x00\x00\x00\x00\x01", RXChecksumOffload: true, ProcessorsPerChannel: 1})
	if e != nil {
		return fail(e)
	}
	if x := s.CreateNIC(1, ep); x != nil {
		return fail(fmt.Errorf("NIC: %s", x))
	}
	addr := tcpip.AddressWithPrefix{Address: tcpip.AddrFrom4([4]byte{192, 0, 2, 1}), PrefixLen: 30}
	if x := s.AddProtocolAddress(1, tcpip.ProtocolAddress{Protocol: ipv4.ProtocolNumber, AddressWithPrefix: addr}, stack.AddressProperties{}); x != nil {
		return fail(fmt.Errorf("gateway: %s", x))
	}
	s.SetRouteTable([]tcpip.Route{{Destination: addr.Subnet(), NIC: 1}})
	s.SetSpoofing(1, true)
	s.SetPromiscuousMode(1, true)
	slots := make(chan struct{}, 512)
	acquire := func(id stack.TransportEndpointID) bool {
		if id.RemoteAddress != guest || id.LocalPort == 0 {
			return false
		}
		select {
		case slots <- struct{}{}:
			return true
		default:
			return false
		}
	}
	dial := func(protocol string, id stack.TransportEndpointID) net.Conn {
		a := netip.AddrFrom4(id.LocalAddress.As4())
		if resolve != nil && netip.MustParsePrefix("10.77.0.0/16").Contains(a) {
			_, target := resolve(a.String())
			if target == nil || id.LocalPort == 9988 {
				return nil
			}
			var c net.Conn
			var e error
			if protocol == "udp4" {
				c, e = target.UDP(int(id.LocalPort))
			} else {
				short, cancel := context.WithTimeout(ctx, 5*time.Second)
				defer cancel()
				c, e = target.Dial(short, int(id.LocalPort))
			}
			if e != nil {
				return nil
			}
			return c
		}
		if !Public(a) {
			return nil
		}
		d := net.Dialer{Timeout: 8 * time.Second}
		conn, err := d.DialContext(ctx, protocol, netip.AddrPortFrom(a, id.LocalPort).String())
		if err != nil {
			return nil
		}
		return conn
	}
	stream := tcp.NewForwarder(s, 0, 128, func(r *tcp.ForwarderRequest) {
		if !acquire(r.ID()) {
			r.Complete(true)
			return
		}
		defer func() { <-slots }()
		out := dial("tcp4", r.ID())
		if out == nil {
			r.Complete(true)
			return
		}
		defer out.Close()
		var q waiter.Queue
		endpoint, err := r.CreateEndpoint(&q)
		r.Complete(err != nil)
		if err != nil {
			return
		}
		in := gonet.NewTCPConn(&q, endpoint)
		defer in.Close()
		stop := context.AfterFunc(ctx, func() { out.Close() })
		defer stop()
		go func() {
			io.Copy(out, in)
			if c, ok := out.(interface{ CloseWrite() error }); ok {
				c.CloseWrite()
			}
		}()
		io.Copy(in, out)
	})
	datagrams := udp.NewForwarder(s, func(r *udp.ForwarderRequest) {
		if !acquire(r.ID()) {
			return
		}
		var q waiter.Queue
		ep, x := r.CreateEndpoint(&q)
		if x != nil {
			<-slots
			return
		}
		go func() {
			defer func() { <-slots }()
			in := gonet.NewUDPConn(&q, ep)
			defer in.Close()
			out := dial("udp4", r.ID())
			if out == nil {
				return
			}
			defer out.Close()
			stop := context.AfterFunc(ctx, func() { out.Close() })
			defer stop()
			pump := func(dst, src net.Conn) {
				buf := make([]byte, 65535)
				for {
					src.SetReadDeadline(time.Now().Add(90 * time.Second))
					n, err := src.Read(buf)
					if err != nil {
						return
					}
					if resolve != nil && r.ID().LocalPort == 53 && src == in {
						if reply := dnsReply(buf[:n], resolve); reply != nil {
							in.Write(reply)
							continue
						}
					}
					if _, err = dst.Write(buf[:n]); err != nil {
						return
					}
				}
			}
			go pump(out, in)
			pump(in, out)
		}()
	})
	s.SetTransportProtocolHandler(tcp.ProtocolNumber, stream.HandlePacket)
	s.SetTransportProtocolHandler(udp.ProtocolNumber, datagrams.HandlePacket)
	return n, nil
}

func (m *machine) UDP(port int) (net.Conn, error) {
	if port < 1 || port > 65535 || port == 9988 {
		return nil, fmt.Errorf("reserved port")
	}
	return gonet.DialUDP(m.net.s, nil, &tcpip.FullAddress{NIC: 1, Addr: guest, Port: uint16(port)}, ipv4.ProtocolNumber)
}
