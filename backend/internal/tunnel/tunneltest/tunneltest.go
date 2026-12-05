// Package tunneltest runs the far ends of tunnels in-process for tests: a
// WireGuard peer (wireguard-go on its own userspace stack, over loopback
// UDP) whose network only the tunnel reaches, and an SSH jump host that
// forwards direct-tcpip channels.
package tunneltest

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"testing"

	"golang.org/x/crypto/curve25519"
	"golang.org/x/crypto/ssh"
	"golang.org/x/net/dns/dnsmessage"
	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"
	"golang.zx2c4.com/wireguard/tun/netstack"
)

// The tunnel network of a WireGuardPeer.
var (
	PeerAddr   = netip.MustParseAddr("10.13.13.1") // the peer, also its DNS server
	ClientAddr = netip.MustParseAddr("10.13.13.2") // the client's Address
	Network    = netip.MustParsePrefix("10.13.13.0/24")
)

// WireGuardPeer is the organizer's end of a WireGuard tunnel. Its network
// (Network) exists only on its own stack: nothing reaches PeerAddr but the
// tunnel.
type WireGuardPeer struct {
	Net *netstack.Net
	// Names are answered by its DNS server (A records), e.g. "ctfd.ctf".
	Names map[string]netip.Addr

	mu         sync.Mutex
	port       int
	publicKey  []byte
	clientPriv []byte
	dev        *device.Device
}

func newKey(t testing.TB) (priv, pub []byte) {
	t.Helper()
	priv = make([]byte, 32)
	if _, err := rand.Read(priv); err != nil {
		t.Fatal(err)
	}
	priv[0] &= 248
	priv[31] = (priv[31] & 127) | 64
	pub, err := curve25519.X25519(priv, curve25519.Basepoint)
	if err != nil {
		t.Fatal(err)
	}
	return priv, pub
}

// NewWireGuardPeer starts a peer listening on a loopback UDP port, with a
// DNS server on PeerAddr:53. It is closed at the end of the test.
func NewWireGuardPeer(t testing.TB) *WireGuardPeer {
	t.Helper()
	priv, pub := newKey(t)
	clientPriv, clientPub := newKey(t)
	dev, tnet, err := netstack.CreateNetTUN([]netip.Addr{PeerAddr}, nil, 1420)
	if err != nil {
		t.Fatal(err)
	}
	wg := device.NewDevice(dev, conn.NewDefaultBind(), device.NewLogger(device.LogLevelSilent, ""))
	t.Cleanup(wg.Close)
	err = wg.IpcSet(fmt.Sprintf("private_key=%s\nlisten_port=0\npublic_key=%s\nallowed_ip=%s/32\n",
		hex.EncodeToString(priv), hex.EncodeToString(clientPub), ClientAddr))
	if err != nil {
		t.Fatal(err)
	}
	if err := wg.Up(); err != nil {
		t.Fatal(err)
	}
	state, err := wg.IpcGet()
	if err != nil {
		t.Fatal(err)
	}
	p := &WireGuardPeer{Net: tnet, Names: map[string]netip.Addr{}, publicKey: pub, clientPriv: clientPriv, dev: wg}
	for _, line := range strings.Split(state, "\n") {
		if v, ok := strings.CutPrefix(line, "listen_port="); ok {
			p.port, _ = strconv.Atoi(v)
		}
	}
	if p.port == 0 {
		t.Fatal("tunneltest: no listen port")
	}
	p.serveDNS(t)
	return p
}

// ClientConf is the wg-quick .conf of the client: Address ClientAddr, DNS
// PeerAddr, and Network through the tunnel.
func (p *WireGuardPeer) ClientConf() string {
	return fmt.Sprintf(`[Interface]
PrivateKey = %s
Address = %s/32
DNS = %s

[Peer]
PublicKey = %s
Endpoint = 127.0.0.1:%d
AllowedIPs = %s
PersistentKeepalive = 25
`, base64.StdEncoding.EncodeToString(p.clientPriv), ClientAddr, PeerAddr,
		base64.StdEncoding.EncodeToString(p.publicKey), p.port, Network)
}

// Endpoint is the peer's loopback UDP address.
func (p *WireGuardPeer) Endpoint() string { return "127.0.0.1:" + strconv.Itoa(p.port) }

// Serve serves h on PeerAddr:port inside the tunnel and returns its URL.
func (p *WireGuardPeer) Serve(t testing.TB, port int, h http.Handler) string {
	t.Helper()
	l, err := p.Net.ListenTCP(&net.TCPAddr{IP: PeerAddr.AsSlice(), Port: port})
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: h}
	go func() { _ = srv.Serve(l) }()
	t.Cleanup(func() { _ = srv.Close() })
	return "http://" + net.JoinHostPort(PeerAddr.String(), strconv.Itoa(port))
}

// serveDNS answers A queries for Names on PeerAddr:53 (UDP).
func (p *WireGuardPeer) serveDNS(t testing.TB) {
	t.Helper()
	c, err := p.Net.ListenUDP(&net.UDPAddr{IP: PeerAddr.AsSlice(), Port: 53})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	go func() {
		buf := make([]byte, 1500)
		for {
			n, from, err := c.ReadFrom(buf)
			if err != nil {
				return
			}
			var msg dnsmessage.Message
			if msg.Unpack(buf[:n]) != nil || len(msg.Questions) == 0 {
				continue
			}
			q := msg.Questions[0]
			msg.Header.Response, msg.Header.Authoritative = true, true
			p.mu.Lock()
			ip, ok := p.Names[strings.TrimSuffix(q.Name.String(), ".")]
			p.mu.Unlock()
			msg.Answers = nil
			switch {
			case ok && q.Type == dnsmessage.TypeA && ip.Is4():
				msg.Answers = []dnsmessage.Resource{{
					Header: dnsmessage.ResourceHeader{Name: q.Name, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET, TTL: 60},
					Body:   &dnsmessage.AResource{A: ip.As4()},
				}}
			case !ok:
				msg.Header.RCode = dnsmessage.RCodeNameError
			}
			out, err := msg.Pack()
			if err == nil {
				_, _ = c.WriteTo(out, from)
			}
		}
	}()
}

// SetName adds a name to the peer's DNS server.
func (p *WireGuardPeer) SetName(name string, ip netip.Addr) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.Names[name] = ip
}

// SSHServer is an SSH jump host on loopback that forwards direct-tcpip
// channels by dialling their targets itself.
type SSHServer struct {
	Addr string // 127.0.0.1:port
	URL  string // ssh://User@Addr
	// HostKey is the server's key as an authorized_keys line.
	HostKey string
	// ClientKey is an OpenSSH private key the server accepts for User;
	// Password is accepted too.
	ClientKey, User, Password string
}

// NewSSHServer starts a jump host, closed at the end of the test.
func NewSSHServer(t testing.TB) *SSHServer {
	t.Helper()
	_, hostPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	hostSigner, err := ssh.NewSignerFromKey(hostPriv)
	if err != nil {
		t.Fatal(err)
	}
	clientPub, clientPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKey(clientPriv, "")
	if err != nil {
		t.Fatal(err)
	}
	authorized, err := ssh.NewPublicKey(clientPub)
	if err != nil {
		t.Fatal(err)
	}
	s := &SSHServer{
		HostKey:   strings.TrimSpace(string(ssh.MarshalAuthorizedKey(hostSigner.PublicKey()))),
		ClientKey: string(pem.EncodeToMemory(block)), User: "ctf", Password: "jump-pass",
	}
	cfg := &ssh.ServerConfig{
		PublicKeyCallback: func(c ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
			if c.User() == s.User && string(k.Marshal()) == string(authorized.Marshal()) {
				return nil, nil
			}
			return nil, errors.New("unknown key")
		},
		PasswordCallback: func(c ssh.ConnMetadata, pw []byte) (*ssh.Permissions, error) {
			if c.User() == s.User && string(pw) == s.Password {
				return nil, nil
			}
			return nil, errors.New("wrong password")
		},
	}
	cfg.AddHostKey(hostSigner)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	s.Addr = l.Addr().String()
	s.URL = "ssh://" + s.User + "@" + s.Addr
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go serveSSH(c, cfg)
		}
	}()
	return s
}

func serveSSH(c net.Conn, cfg *ssh.ServerConfig) {
	sc, chans, reqs, err := ssh.NewServerConn(c, cfg)
	if err != nil {
		_ = c.Close()
		return
	}
	defer sc.Close()
	go func() {
		for r := range reqs {
			_ = r.Reply(r.Type == "keepalive@openssh.com", nil)
		}
	}()
	for nc := range chans {
		if nc.ChannelType() != "direct-tcpip" {
			_ = nc.Reject(ssh.UnknownChannelType, "only direct-tcpip")
			continue
		}
		var target struct {
			Host       string
			Port       uint32
			OriginHost string
			OriginPort uint32
		}
		if err := ssh.Unmarshal(nc.ExtraData(), &target); err != nil {
			_ = nc.Reject(ssh.ConnectionFailed, "bad request")
			continue
		}
		up, err := net.Dial("tcp", net.JoinHostPort(target.Host, strconv.Itoa(int(target.Port))))
		if err != nil {
			_ = nc.Reject(ssh.ConnectionFailed, err.Error())
			continue
		}
		ch, chReqs, err := nc.Accept()
		if err != nil {
			_ = up.Close()
			continue
		}
		go ssh.DiscardRequests(chReqs)
		go pipe(ch, up)
	}
}

// pipe copies both ways until either side closes.
func pipe(a io.ReadWriteCloser, b io.ReadWriteCloser) {
	done := make(chan struct{}, 2)
	go func() { _, _ = io.Copy(a, b); done <- struct{}{} }()
	go func() { _, _ = io.Copy(b, a); done <- struct{}{} }()
	<-done
	_ = a.Close()
	_ = b.Close()
}
