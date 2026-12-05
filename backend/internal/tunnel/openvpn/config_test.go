package openvpn

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"testing"
	"time"
)

// testPKI is a CA with a server and a client certificate, in PEM.
type testPKI struct {
	ca, serverCert, serverKey, clientCert, clientKey string
	server, client                                   *x509.Certificate
}

func newTestPKI(t *testing.T) *testPKI {
	t.Helper()
	caKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "Test CA"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	caCert, _ := x509.ParseCertificate(caDER)
	p := &testPKI{ca: pemString("CERTIFICATE", caDER)}
	issue := func(serial int64, subject pkix.Name, eku x509.ExtKeyUsage) (string, string, *x509.Certificate) {
		key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		tmpl := &x509.Certificate{
			SerialNumber: big.NewInt(serial),
			Subject:      subject,
			NotBefore:    time.Now().Add(-time.Hour),
			NotAfter:     time.Now().Add(time.Hour),
			KeyUsage:     x509.KeyUsageDigitalSignature,
			ExtKeyUsage:  []x509.ExtKeyUsage{eku},
		}
		der, err := x509.CreateCertificate(rand.Reader, tmpl, caCert, &key.PublicKey, caKey)
		if err != nil {
			t.Fatal(err)
		}
		keyDER, _ := x509.MarshalPKCS8PrivateKey(key)
		cert, _ := x509.ParseCertificate(der)
		return pemString("CERTIFICATE", der), pemString("PRIVATE KEY", keyDER), cert
	}
	p.serverCert, p.serverKey, p.server = issue(2, pkix.Name{Country: []string{"TW"}, Organization: []string{"Centrum"}, CommonName: "server-1"}, x509.ExtKeyUsageServerAuth)
	p.clientCert, p.clientKey, p.client = issue(3, pkix.Name{CommonName: "client"}, x509.ExtKeyUsageClientAuth)
	return p
}

func pemString(typ string, der []byte) string {
	return string(pem.EncodeToMemory(&pem.Block{Type: typ, Bytes: der}))
}

// staticKey formats 256 bytes, all fill, as an OpenVPN static key.
func staticKey(fill byte) string {
	var b strings.Builder
	b.WriteString("#\n# 2048 bit OpenVPN static key\n#\n-----BEGIN OpenVPN Static key V1-----\n")
	line := hex.EncodeToString(slices.Repeat([]byte{fill}, 16))
	for range 16 {
		b.WriteString(line + "\n")
	}
	b.WriteString("-----END OpenVPN Static key V1-----\n")
	return b.String()
}

func block(tag, body string) string {
	return fmt.Sprintf("<%s>\n%s</%s>\n", tag, body, tag)
}

func TestParseHTB(t *testing.T) {
	p := newTestPKI(t)
	text := `client
dev tun
proto udp
remote edge-eu-free-1.hackthebox.eu 1337
resolv-retry infinite
nobind
persist-key
persist-tun
remote-cert-tls server
comp-lzo
verb 3
data-ciphers-fallback AES-128-CBC
data-ciphers AES-256-CBC:AES-256-CFB:AES-256-CFB1:AES-256-CFB8:AES-256-OFB:AES-256-GCM
tls-cipher "DEFAULT:@SECLEVEL=0"
auth SHA256
key-direction 1
` + block("ca", p.ca) + block("cert", p.clientCert) + block("key", p.clientKey) + block("tls-auth", staticKey(0xab))
	cfg, err := Parse(text, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if want := []Remote{{Host: "edge-eu-free-1.hackthebox.eu", Port: "1337", Network: "udp"}}; !slices.Equal(cfg.Remotes, want) {
		t.Errorf("remotes %v, want %v", cfg.Remotes, want)
	}
	if !slices.Equal(cfg.dataCiphers, []string{"AES-256-CBC", "AES-256-GCM"}) || cfg.fallback != "AES-128-CBC" {
		t.Errorf("data ciphers %v, fallback %q", cfg.dataCiphers, cfg.fallback)
	}
	if cfg.auth != "SHA256" || cfg.keyDirection != 1 || cfg.comp != compLZO || !cfg.remoteCertTLS {
		t.Errorf("auth %s, key-direction %d, compression %d, remote-cert-tls %v", cfg.auth, cfg.keyDirection, cfg.comp, cfg.remoteCertTLS)
	}
	if len(cfg.tlsAuth) != 256 || cfg.tlsAuth[0] != 0xab || cfg.cert == nil || cfg.authUserPass {
		t.Error("the tls-auth key, the certificate or auth-user-pass is wrong")
	}
	for _, d := range []string{"resolv-retry", "nobind", "persist-key", "persist-tun", "verb", "tls-cipher"} {
		if !slices.Contains(cfg.Ignored, d) {
			t.Errorf("Ignored %v lacks %s", cfg.Ignored, d)
		}
	}
	if slices.Contains(cfg.Ignored, "client") || slices.Contains(cfg.Ignored, "dev") {
		t.Errorf("Ignored %v lists directives that apply", cfg.Ignored)
	}
}

func TestParseModern(t *testing.T) {
	p := newTestPKI(t)
	text := `--client
remote vpn1.example.org
remote 192.0.2.1 443 tcp-client
remote vpn2.example.org 1195 udp6
port 1200
cipher AES-256-CBC
data-ciphers ?CHACHA20-POLY1305:DEFAULT
verify-x509-name "server-1" name
keepalive 5 30  # inline comment
tun-mtu 1400
pull-filter ignore "redirect-gateway"
route 10.10.0.0 255.255.0.0
dhcp-option DNS 10.10.0.53
auth-user-pass
<auth-user-pass>
alice
s3cret
</auth-user-pass>
` + block("ca", p.ca) + block("tls-crypt", staticKey(0x5a))
	cfg, err := Parse(text, "", "")
	if err != nil {
		t.Fatal(err)
	}
	want := []Remote{
		{Host: "vpn1.example.org", Port: "1200", Network: "udp"},
		{Host: "192.0.2.1", Port: "443", Network: "tcp"},
		{Host: "vpn2.example.org", Port: "1195", Network: "udp6"},
	}
	if !slices.Equal(cfg.Remotes, want) {
		t.Errorf("remotes %v, want %v", cfg.Remotes, want)
	}
	if want := []string{"CHACHA20-POLY1305", "AES-256-GCM", "AES-128-GCM", "AES-256-CBC"}; !slices.Equal(cfg.dataCiphers, want) {
		t.Errorf("data ciphers %v, want %v", cfg.dataCiphers, want)
	}
	if cfg.username != "alice" || cfg.password != "s3cret" || cfg.cert != nil || len(cfg.tlsCrypt) != 256 {
		t.Error("the credentials, the certificate or the tls-crypt key is wrong")
	}
	if cfg.verifyName != "server-1" || cfg.verifyType != "name" {
		t.Errorf("verify-x509-name %q %q", cfg.verifyName, cfg.verifyType)
	}
	if cfg.ping != 5*time.Second || cfg.pingRestart != 30*time.Second || cfg.mtu != 1400 {
		t.Errorf("ping %v, ping-restart %v, mtu %d", cfg.ping, cfg.pingRestart, cfg.mtu)
	}
	if len(cfg.pullFilters) != 1 || len(cfg.routes) != 1 || len(cfg.dns) != 1 {
		t.Errorf("pull filters %v, routes %v, dns %v", cfg.pullFilters, cfg.routes, cfg.dns)
	}

	// The credentials Parse gets win over the inline block.
	if cfg, err = Parse(text, "bob", "pw"); err != nil || cfg.username != "bob" || cfg.password != "pw" {
		t.Errorf("explicit credentials: %v, %q", err, cfg.username)
	}
}

func TestParseRejects(t *testing.T) {
	p := newTestPKI(t)
	base := "client\nremote vpn.example.org 1194\n" + block("ca", p.ca) + block("cert", p.clientCert) + block("key", p.clientKey)
	tests := []struct {
		name, text, want string
	}{
		{"ca file", "client\nremote a\nca ca.crt\n", "must be an inline <ca> block"},
		{"cert file", base + "cert client.crt\n", "must be an inline <cert> block"},
		{"tls-auth file", base + "tls-auth ta.key 1\n", "must be an inline <tls-auth> block"},
		{"tls-crypt file", base + "tls-crypt tc.key\n", "must be an inline <tls-crypt> block"},
		{"inline without block", base + "tls-auth [inline] 1\n", "has no <tls-auth> block"},
		{"plugin", base + "plugin /usr/lib/openvpn/plugin.so\n", "plugins are not supported"},
		{"fragment", base + "fragment 1300\n", "fragment is not supported"},
		{"tap", base + "dev tap\n", "only tun"},
		{"lz4", base + "compress lz4\n", "compress lz4 is not supported"},
		{"lz4-v2", base + "compress lz4-v2\n", "compress lz4-v2 is not supported"},
		{"tls-crypt-v2", base + "tls-crypt-v2 client.key\n", "tls-crypt-v2 is not supported"},
		{"tls-crypt-v2 block", base + block("tls-crypt-v2", "x\n"), "tls-crypt-v2 is not supported"},
		{"connection", base + block("connection", "remote b\n"), "<connection> blocks are not supported"},
		{"pkcs12", base + block("pkcs12", "x\n"), "PKCS#12 is not supported"},
		{"proxy", base + "http-proxy 10.0.0.1 8080\n", "proxies are not supported"},
		{"no remote", "client\n" + block("ca", p.ca) + block("cert", p.clientCert) + block("key", p.clientKey), "no remote"},
		{"no ca", "client\nremote a\n" + block("cert", p.clientCert) + block("key", p.clientKey), "no <ca>"},
		{"cert without key", "client\nremote a\n" + block("ca", p.ca) + block("cert", p.clientCert), "go together"},
		{"no credentials", "client\nremote a\n" + block("ca", p.ca), "no auth-user-pass"},
		{"auth-user-pass without username", "client\nremote a\nauth-user-pass\n" + block("ca", p.ca), "needs a username"},
		{"bad static key", base + block("tls-auth", "-----BEGIN OpenVPN Static key V1-----\nabcd\n-----END OpenVPN Static key V1-----\n"), "has 2 bytes, not 256"},
		{"unclosed block", base + "<tls-auth>\nx\n", "has no </tls-auth>"},
		{"bad proto", base + "proto sctp\n", "protocol \"sctp\" is not supported"},
		{"bad port", "client\nremote a 70000\n" + block("ca", p.ca) + block("cert", p.clientCert) + block("key", p.clientKey), "bad port"},
		{"no supported cipher", base + "data-ciphers BF-CBC:AES-256-CFB\n", "none of the data ciphers"},
		{"bad digest", base + "auth MD5\n", "digest MD5 is not supported"},
		{"both wrappers", base + block("tls-auth", staticKey(1)) + block("tls-crypt", staticKey(2)), "can't be used together"},
		{"server config", base + "mode server\n", "server configuration"},
		{"unterminated quote", base + "verify-x509-name \"abc\n", "unterminated quote"},
	}
	for _, tt := range tests {
		_, err := Parse(tt.text, "", "")
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: %v, want %q", tt.name, err, tt.want)
		}
	}
}

func TestTokenize(t *testing.T) {
	tests := map[string][]string{
		`remote a 1194 udp`:              {"remote", "a", "1194", "udp"},
		`verify-x509-name "C=TW, CN=x"`:  {"verify-x509-name", "C=TW, CN=x"},
		`pull-filter ignore 'route 10.'`: {"pull-filter", "ignore", "route 10."},
		`a b\ c # comment`:               {"a", "b c"},
		`a "x\"y" ;comment`:              {"a", `x"y`},
		`auth-user-pass`:                 {"auth-user-pass"},
	}
	for in, want := range tests {
		got, err := tokenize(in)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("tokenize(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
}

func TestVerifyPeer(t *testing.T) {
	p := newTestPKI(t)
	other := newTestPKI(t)
	parse := func(extra string) *Config {
		t.Helper()
		cfg, err := Parse("client\nremote a\n"+extra+block("ca", p.ca)+block("cert", p.clientCert)+block("key", p.clientKey), "", "")
		if err != nil {
			t.Fatal(err)
		}
		return cfg
	}
	fp := sha256.Sum256(p.server.Raw)
	tests := []struct {
		name    string
		extra   string
		certs   []*x509.Certificate
		wantErr string
	}{
		{"chain", "", []*x509.Certificate{p.server}, ""},
		{"other CA", "", []*x509.Certificate{other.server}, "the server's certificate"},
		{"remote-cert-tls", "remote-cert-tls server\n", []*x509.Certificate{p.server}, ""},
		{"remote-cert-tls with a client certificate", "remote-cert-tls server\n", []*x509.Certificate{p.client}, "not for TLS servers"},
		{"name", "verify-x509-name server-1 name\n", []*x509.Certificate{p.server}, ""},
		{"wrong name", "verify-x509-name server-2 name\n", []*x509.Certificate{p.server}, "verify-x509-name"},
		{"name-prefix", "verify-x509-name server- name-prefix\n", []*x509.Certificate{p.server}, ""},
		{"subject", "verify-x509-name 'C=TW, O=Centrum, CN=server-1'\n", []*x509.Certificate{p.server}, ""},
		{"wrong subject", "verify-x509-name 'CN=server-1'\n", []*x509.Certificate{p.server}, "is for \"C=TW, O=Centrum, CN=server-1\""},
		{"fingerprint", "peer-fingerprint " + hex.EncodeToString(fp[:]) + "\n", []*x509.Certificate{p.server}, ""},
		{"wrong fingerprint", "peer-fingerprint " + strings.Repeat("00:", 31) + "00\n", []*x509.Certificate{p.server}, "no peer-fingerprint"},
		{"no certificate", "", nil, "no certificate"},
	}
	for _, tt := range tests {
		err := parse(tt.extra).verifyPeer(tt.certs)
		if (tt.wantErr == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), tt.wantErr)) {
			t.Errorf("%s: %v, want %q", tt.name, err, tt.wantErr)
		}
	}
}
