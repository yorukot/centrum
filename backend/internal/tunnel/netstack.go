package tunnel

import (
	"context"
	"net"
	"net/netip"
	"sync"
	"time"

	"golang.zx2c4.com/wireguard/tun"
	"golang.zx2c4.com/wireguard/tun/netstack"

	"github.com/yorukot/centrum/backend/internal/competition/provider"
)

// The packet drivers (WireGuard, OpenVPN) carry IP packets. Each feeds
// a userspace TCP/IP stack (gVisor, through wireguard-go's netstack) that
// owns the tunnel's addresses, and packetTunnel dials per destination:
//
//   - a name resolves through the tunnel's DNS servers, falling back to the
//     host's resolver;
//   - an address inside the tunnel's routes is dialled through the stack,
//     without the guard;
//   - any other address is dialled directly through the guard, so CTFd files
//     redirected to public storage still download.

// dnsTimeout bounds one lookup through the tunnel's DNS before the host's
// resolver is asked instead.
const dnsTimeout = 5 * time.Second

// packetTunnel is a Tunnel over a userspace stack.
type packetTunnel struct {
	stack  *netstack.Net
	routes []netip.Prefix
	dns    bool // the stack has DNS servers
	outer  *net.Dialer
	close  func() // closes the protocol, which closes the stack's device
	// done is closed when a bridged packet source stops by itself (an
	// OpenVPN session that ended), so the tunnel is down for good.
	done     chan struct{}
	downOnce sync.Once
}

// newStack creates the stack with the tunnel's own addresses and DNS
// servers. The caller connects the returned device to the protocol (a
// WireGuard device, or bridge for a packet source) and sets close.
func newStack(addrs, dns []netip.Addr, mtu int, routes []netip.Prefix, guard provider.Network) (tun.Device, *packetTunnel, error) {
	dev, stack, err := netstack.CreateNetTUN(addrs, dns, mtu)
	if err != nil {
		return nil, nil, err
	}
	return dev, &packetTunnel{stack: stack, routes: routes, dns: len(dns) > 0, outer: guard.Dialer(), done: make(chan struct{})}, nil
}

// down marks the tunnel down for good.
func (t *packetTunnel) down() { t.downOnce.Do(func() { close(t.done) }) }

func (t *packetTunnel) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	ips, err := t.resolve(ctx, host)
	if err != nil {
		return nil, err
	}
	var first error
	for _, ip := range ips {
		target := net.JoinHostPort(ip.String(), port)
		var c net.Conn
		if t.inside(ip) {
			c, err = t.stack.DialContext(ctx, network, target)
		} else {
			c, err = t.outer.DialContext(ctx, network, target)
		}
		if err == nil {
			return c, nil
		}
		if first == nil {
			first = err
		}
	}
	return nil, first
}

func (t *packetTunnel) Close() error {
	t.close()
	return nil
}

// inside reports whether ip is in the tunnel's routes.
func (t *packetTunnel) inside(ip netip.Addr) bool {
	ip = ip.Unmap()
	for _, p := range t.routes {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

// resolve looks host up through the tunnel's DNS servers, then the host's
// resolver.
func (t *packetTunnel) resolve(ctx context.Context, host string) ([]netip.Addr, error) {
	if ip, err := netip.ParseAddr(host); err == nil {
		return []netip.Addr{ip}, nil
	}
	if t.dns {
		lctx, cancel := context.WithTimeout(ctx, dnsTimeout)
		names, err := t.stack.LookupContextHost(lctx, host)
		cancel()
		var ips []netip.Addr
		for _, n := range names {
			if ip, err := netip.ParseAddr(n); err == nil {
				ips = append(ips, ip)
			}
		}
		if err == nil && len(ips) > 0 {
			return ips, nil
		}
	}
	return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
}

// packetSource carries IP packets one at a time, as an OpenVPN session will.
type packetSource interface {
	ReadPacket(buf []byte) (int, error) // one inbound packet
	WritePacket(pkt []byte) error       // one outbound packet
}

// bridge copies packets between a stack's device and src, one goroutine each
// way, until either side fails. Closing the device or src ends both. src
// ending by itself calls down.
func bridge(dev tun.Device, src packetSource, mtu int, down func()) {
	go func() { // the stack sends
		bufs, sizes := [][]byte{make([]byte, mtu)}, []int{0}
		for {
			n, err := dev.Read(bufs, sizes, 0)
			if err != nil {
				return
			}
			for i := range n {
				if src.WritePacket(bufs[i][:sizes[i]]) != nil {
					return
				}
			}
		}
	}()
	go func() { // the stack receives
		buf := make([]byte, 65535)
		for {
			n, err := src.ReadPacket(buf)
			if err != nil {
				down()
				return
			}
			if _, err := dev.Write([][]byte{buf[:n]}, 0); err != nil {
				return
			}
		}
	}()
}
