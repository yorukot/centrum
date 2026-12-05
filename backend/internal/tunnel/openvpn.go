package tunnel

import (
	"context"
	"fmt"
	"log/slog"
	"net/netip"

	"github.com/yorukot/centrum/backend/internal/competition/provider"
	"github.com/yorukot/centrum/backend/internal/tunnel/openvpn"
)

// ovpnDefaultMTU is the tunnel MTU when the server pushes none (OpenVPN's
// tun-mtu default).
const ovpnDefaultMTU = 1500

// openOpenVPN connects through the server's own OpenVPN client
// (internal/tunnel/openvpn) and bridges its packets into a userspace stack.
// validateOpenVPN checks what agent machines' openvpn needs; the client's
// parser adds what it supports, and its refusal is shown as it is, since
// the text is ours.
func openOpenVPN(ctx context.Context, cfg Config, guard provider.Network) (Tunnel, error) {
	conf, err := openvpn.Parse(cfg.Conf, cfg.Username, cfg.Password)
	if err != nil {
		return nil, unreachable(err, "the server's OpenVPN client can't use this config: %v", err)
	}
	// The client's messages carry no secret. Debug: a dropped packet logs
	// one each.
	logf := func(format string, args ...any) { slog.Debug(fmt.Sprintf(format, args...)) }
	sess, err := openvpn.Dial(ctx, conf, guard.Dialer().DialContext, logf)
	if err != nil {
		return nil, err
	}
	info := sess.Info()
	addrs := make([]netip.Addr, len(info.Addresses))
	routes := append([]netip.Prefix{}, info.Routes...)
	for i, a := range info.Addresses {
		addrs[i] = a.Addr()
		routes = append(routes, a.Masked())
	}
	if info.RedirectGateway {
		routes = append(routes, netip.MustParsePrefix("0.0.0.0/0"), netip.MustParsePrefix("::/0"))
	}
	mtu := info.MTU
	if mtu == 0 {
		mtu = ovpnDefaultMTU
	}
	dev, t, err := newStack(addrs, info.DNS, mtu, routes, guard)
	if err != nil {
		_ = sess.Close()
		return nil, err
	}
	t.close = func() {
		_ = sess.Close()
		_ = dev.Close()
	}
	bridge(dev, sess, mtu, t.down)
	return t, nil
}
