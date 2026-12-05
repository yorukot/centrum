package openvpn

import (
	"bufio"
	"cmp"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Config is a client configuration that Parse checked. Its exported fields
// are for showing; the rest is used by Dial.
type Config struct {
	// Remotes are the servers to try, in order.
	Remotes []Remote
	// Ignored lists the directives and blocks Parse skipped because a
	// userspace client has no use for them, such as verb, persist-tun or a
	// script hook.
	Ignored []string

	ca            *x509.CertPool
	fingerprints  [][sha256.Size]byte
	cert          *tls.Certificate
	remoteCertTLS bool
	verifyName    string
	verifyType    string // subject, name or name-prefix

	authUserPass bool
	username     string
	password     string

	tlsAuth      []byte // the 256-byte static key, or nil
	keyDirection int    // 0, 1, or -1 when not set
	tlsCrypt     []byte // the 256-byte static key, or nil

	auth        string   // the HMAC digest of tls-auth and of CBC data packets
	dataCiphers []string // the ciphers to announce, in order
	fallback    string   // the cipher of a server that pushes none

	comp        compression
	ping        time.Duration
	pingRestart time.Duration
	mtu         int

	pullFilters     []pullFilter
	routeNoPull     bool
	redirectGateway bool
	routes          []netip.Prefix
	dns             []netip.Addr

	// legacyKeys stops announcing tls-ekm, so that a server derives the data
	// keys with the legacy PRF. Only the interop test sets it: a current
	// OpenVPN server has no option to refuse tls-ekm.
	legacyKeys bool
}

// Remote is one remote directive.
type Remote struct {
	Host string
	Port string
	// Network is "udp" or "tcp", with a "4" or "6" suffix when the
	// configuration pins the address family.
	Network string
}

type pullFilter struct {
	action string // accept, ignore or reject
	prefix string
}

// defaultDataCiphers is the data-ciphers default of OpenVPN 2.6.
var defaultDataCiphers = []string{"AES-256-GCM", "AES-128-GCM", "CHACHA20-POLY1305"}

// Parse reads an .ovpn configuration, with its certificates and keys inline,
// and the credentials for auth-user-pass, which may be empty. It rejects what
// this client can't do, such as a file reference, a plugin or tap mode.
func Parse(text, username, password string) (*Config, error) {
	cfg := &Config{
		keyDirection: -1,
		auth:         "SHA1",
		mtu:          1500,
		pingRestart:  120 * time.Second, // the client default, until the server pushes one
		username:     username,
		password:     password,
	}
	p := parser{cfg: cfg, blocks: map[string]string{}, inline: map[string]bool{}, proto: "udp", port: "1194"}
	if err := p.parse(text); err != nil {
		return nil, err
	}
	if err := p.finish(); err != nil {
		return nil, err
	}
	return cfg, nil
}

type parser struct {
	cfg    *Config
	blocks map[string]string // inline blocks by tag
	inline map[string]bool   // directives that named [inline]

	proto, port string
	remotes     [][]string // the arguments of each remote directive
	cipher      string
	ciphers     []string
	fallback    string
}

func (p *parser) parse(text string) error {
	sc := bufio.NewScanner(strings.NewReader(text))
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	line := 0
	for sc.Scan() {
		line++
		s := strings.TrimSpace(sc.Text())
		if s == "" || s[0] == '#' || s[0] == ';' {
			continue
		}
		if tag, ok := blockTag(s); ok {
			start := line
			var body strings.Builder
			closed := false
			for sc.Scan() {
				line++
				if strings.TrimSpace(sc.Text()) == "</"+tag+">" {
					closed = true
					break
				}
				body.WriteString(sc.Text())
				body.WriteByte('\n')
			}
			if !closed {
				return fmt.Errorf("line %d: <%s> has no </%s>", start, tag, tag)
			}
			if err := p.block(tag, body.String()); err != nil {
				return fmt.Errorf("line %d: %w", start, err)
			}
			continue
		}
		args, err := tokenize(s)
		if err != nil {
			return fmt.Errorf("line %d: %w", line, err)
		}
		if len(args) == 0 {
			continue
		}
		name := strings.TrimPrefix(args[0], "--")
		if err := p.directive(name, args[1:]); err != nil {
			return fmt.Errorf("line %d: %s: %w", line, name, err)
		}
	}
	return sc.Err()
}

// blockTag reports whether s opens an inline block, such as <ca>.
func blockTag(s string) (string, bool) {
	if len(s) < 3 || s[0] != '<' || s[len(s)-1] != '>' || s[1] == '/' {
		return "", false
	}
	tag := s[1 : len(s)-1]
	if strings.ContainsAny(tag, " \t<>") {
		return "", false
	}
	return tag, true
}

// tokenize splits a directive line as OpenVPN does: on white space, with
// single or double quotes and backslash escapes, until a comment.
func tokenize(s string) ([]string, error) {
	var args []string
	var cur strings.Builder
	inToken := false
	quote := byte(0)
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote == '\'':
			if c == '\'' {
				quote = 0
			} else {
				cur.WriteByte(c)
			}
		case c == '\\' && i+1 < len(s):
			i++
			cur.WriteByte(s[i])
			inToken = true
		case quote == '"':
			if c == '"' {
				quote = 0
			} else {
				cur.WriteByte(c)
			}
		case c == '"' || c == '\'':
			quote = c
			inToken = true
		case c == ' ' || c == '\t':
			if inToken {
				args = append(args, cur.String())
				cur.Reset()
				inToken = false
			}
		case (c == '#' || c == ';') && !inToken:
			return args, nil
		default:
			cur.WriteByte(c)
			inToken = true
		}
	}
	if quote != 0 {
		return nil, errors.New("unterminated quote")
	}
	if inToken {
		args = append(args, cur.String())
	}
	return args, nil
}

// ignored are directives a userspace client has no use for: logging, the
// daemon, the tun device and the host's routes, scripts, and TLS tuning that
// Go's crypto/tls decides itself.
var ignored = map[string]bool{
	"allow-compression": true, "allow-pull-fqdn": true, "askpass": true, "auth-nocache": true,
	"auth-retry": true, "bind": true, "block-ipv6": true, "block-outside-dns": true, "cd": true,
	"chroot": true, "comp-noadapt": true, "connect-retry": true, "connect-retry-max": true,
	"connect-timeout": true, "daemon": true, "dhcp-release": true, "dhcp-renew": true, "down": true,
	"down-pre": true, "ecdh-curve": true, "explicit-exit-notify": true, "fast-io": true, "float": true,
	"group": true, "hand-window": true, "ifconfig": true, "ifconfig-noexec": true,
	"ifconfig-nowarn": true, "ignore-unknown-option": true, "inactive": true, "ip-win32": true,
	"ipchange": true, "iproute": true, "link-mtu": true, "local": true, "log": true,
	"log-append": true, "lport": true, "machine-readable-output": true, "management": true,
	"management-hold": true, "management-query-passwords": true, "mssfix": true,
	"mtu-disc": true, "mtu-test": true, "mute": true, "mute-replay-warnings": true, "nice": true,
	"nobind": true, "persist-key": true, "persist-local-ip": true, "persist-remote-ip": true,
	"persist-tun": true, "ping-timer-rem": true, "push-peer-info": true, "rcvbuf": true,
	"redirect-private": true, "register-dns": true, "remote-random": true,
	"remote-random-hostname": true, "reneg-bytes": true, "reneg-pkts": true, "reneg-sec": true,
	"replay-window": true, "resolv-retry": true, "route-delay": true, "route-method": true,
	"route-metric": true, "route-noexec": true, "route-pre-down": true, "route-table": true,
	"route-up": true, "script-security": true, "server-poll-timeout": true, "setenv": true,
	"setenv-safe": true, "single-session": true, "sndbuf": true, "status": true,
	"suppress-timestamps": true, "tap-sleep": true, "tls-cert-profile": true,
	"tls-cipher": true, "tls-ciphersuites": true, "tls-exit": true, "tls-groups": true,
	"tls-timeout": true, "tls-verify": true, "tls-version-max": true, "tls-version-min": true,
	"topology": true, "tran-window": true, "tun-ipv6": true, "tun-mtu-extra": true, "up": true,
	"up-delay": true, "up-restart": true, "user": true, "verb": true, "writepid": true,
	"x509-username-field": true, "keysize": true,
}

// rejected are directives this client can't honor; ignoring them would
// connect differently than the organizer intended, or not at all.
var rejected = map[string]string{
	"plugin":               "plugins are not supported",
	"fragment":             "fragment is not supported",
	"tls-crypt-v2":         "tls-crypt-v2 is not supported; ask for a tls-crypt or tls-auth profile",
	"pkcs12":               "PKCS#12 is not supported; use <ca>, <cert> and <key> blocks",
	"secret":               "static key mode is not supported",
	"http-proxy":           "proxies are not supported",
	"http-proxy-option":    "proxies are not supported",
	"socks-proxy":          "proxies are not supported",
	"static-challenge":     "challenge/response authentication is not supported",
	"ns-cert-type":         "ns-cert-type is not supported; use remote-cert-tls server",
	"verify-hash":          "verify-hash is not supported; use peer-fingerprint",
	"crl-verify":           "crl-verify is not supported",
	"remote-cert-ku":       "remote-cert-ku with values is not supported; use remote-cert-tls server",
	"tls-server":           "this is a server configuration",
	"server":               "this is a server configuration",
	"mode":                 "this is a server configuration",
	"connection":           "<connection> blocks are not supported; use remote lines",
	"http-proxy-user-pass": "proxies are not supported",
}

// fileDirectives take a file, which must be [inline] with a block.
var fileDirectives = map[string]bool{"ca": true, "cert": true, "key": true, "extra-certs": true, "tls-auth": true, "tls-crypt": true}

func (p *parser) directive(name string, args []string) error {
	cfg := p.cfg
	if msg, ok := rejected[name]; ok {
		if name == "remote-cert-ku" && len(args) == 0 {
			return nil // remote-cert-tls checks the key usage too
		}
		return errors.New(msg)
	}
	if fileDirectives[name] {
		if len(args) == 0 || args[0] != "[inline]" {
			return fmt.Errorf("must be an inline <%s> block, not a file", name)
		}
		p.inline[name] = true
		if name == "tls-auth" && len(args) > 1 {
			return p.setKeyDirection(args[1])
		}
		return nil
	}
	switch name {
	case "client", "tls-client", "pull", "key-method":
		if name == "key-method" && (len(args) != 1 || args[0] != "2") {
			return errors.New("only key-method 2 is supported")
		}
	case "dev", "dev-type":
		if len(args) == 0 || !strings.HasPrefix(args[0], "tun") {
			return errors.New("only tun is supported, not tap")
		}
	case "proto":
		if len(args) != 1 {
			return errors.New("needs one protocol")
		}
		p.proto = args[0]
	case "port", "rport":
		if len(args) != 1 {
			return errors.New("needs one port")
		}
		p.port = args[0]
	case "remote":
		if len(args) == 0 || len(args) > 3 {
			return errors.New("needs a host, and optionally a port and a protocol")
		}
		p.remotes = append(p.remotes, args)
	case "key-direction":
		if len(args) != 1 {
			return errors.New("needs 0 or 1")
		}
		return p.setKeyDirection(args[0])
	case "auth-user-pass":
		cfg.authUserPass = true
	case "remote-cert-tls":
		if len(args) != 1 || args[0] != "server" {
			return errors.New("only remote-cert-tls server is supported")
		}
		cfg.remoteCertTLS = true
	case "remote-cert-eku":
		if len(args) != 1 || (args[0] != "TLS Web Server Authentication" && args[0] != "serverAuth" && args[0] != "1.3.6.1.5.5.7.3.1") {
			return errors.New("only the TLS Web Server Authentication usage is supported")
		}
		cfg.remoteCertTLS = true
	case "verify-x509-name":
		if len(args) == 0 || len(args) > 2 {
			return errors.New("needs a name and optionally a type")
		}
		cfg.verifyName, cfg.verifyType = args[0], "subject"
		if len(args) == 2 {
			cfg.verifyType = args[1]
		}
		if !slices.Contains([]string{"subject", "name", "name-prefix"}, cfg.verifyType) {
			return fmt.Errorf("type %q is not supported", cfg.verifyType)
		}
	case "peer-fingerprint":
		return p.fingerprints(strings.Join(args, " "))
	case "cipher":
		if len(args) != 1 {
			return errors.New("needs one cipher")
		}
		p.cipher = strings.ToUpper(args[0])
	case "data-ciphers", "ncp-ciphers":
		if len(args) != 1 {
			return errors.New("needs a colon-separated list")
		}
		p.ciphers = nil
		for c := range strings.SplitSeq(args[0], ":") {
			c = strings.ToUpper(strings.TrimPrefix(c, "?"))
			if c == "DEFAULT" {
				p.ciphers = append(p.ciphers, defaultDataCiphers...)
			} else if c != "" {
				p.ciphers = append(p.ciphers, c)
			}
		}
	case "data-ciphers-fallback":
		if len(args) != 1 {
			return errors.New("needs one cipher")
		}
		p.fallback = strings.ToUpper(args[0])
	case "auth":
		if len(args) != 1 {
			return errors.New("needs one digest")
		}
		d := strings.ToUpper(args[0])
		if _, ok := digests[d]; !ok {
			return fmt.Errorf("digest %s is not supported; use SHA1, SHA256 or SHA512", args[0])
		}
		cfg.auth = d
	case "comp-lzo":
		cfg.comp = compLZO
	case "compress":
		c, err := parseCompress(args)
		if err != nil {
			return err
		}
		cfg.comp = c
	case "ping":
		return setSeconds(&cfg.ping, args)
	case "ping-restart", "ping-exit":
		return setSeconds(&cfg.pingRestart, args)
	case "keepalive":
		if len(args) != 2 {
			return errors.New("needs an interval and a timeout")
		}
		if err := setSeconds(&cfg.ping, args[:1]); err != nil {
			return err
		}
		return setSeconds(&cfg.pingRestart, args[1:])
	case "tun-mtu":
		if len(args) == 0 {
			return errors.New("needs a size")
		}
		n, err := strconv.Atoi(args[0])
		if err != nil || n < 576 || n > 65535 {
			return fmt.Errorf("bad size %q", args[0])
		}
		cfg.mtu = n
	case "pull-filter":
		if len(args) != 2 || !slices.Contains([]string{"accept", "ignore", "reject"}, args[0]) {
			return errors.New("needs accept, ignore or reject, and a text")
		}
		cfg.pullFilters = append(cfg.pullFilters, pullFilter{action: args[0], prefix: args[1]})
	case "route-nopull":
		cfg.routeNoPull = true
	case "redirect-gateway":
		cfg.redirectGateway = true
	case "route", "route-ipv6", "dhcp-option", "dns":
		var info pushed
		info.apply(name, args)
		cfg.routes = append(cfg.routes, info.routes...)
		cfg.dns = append(cfg.dns, info.dns...)
	default:
		cfg.Ignored = append(cfg.Ignored, name)
	}
	return nil
}

func (p *parser) setKeyDirection(s string) error {
	switch s {
	case "0":
		p.cfg.keyDirection = 0
	case "1":
		p.cfg.keyDirection = 1
	default:
		return fmt.Errorf("key direction %q is not 0 or 1", s)
	}
	return nil
}

func (p *parser) fingerprints(s string) error {
	for f := range strings.FieldsSeq(s) {
		b, err := hex.DecodeString(strings.ReplaceAll(f, ":", ""))
		if err != nil || len(b) != sha256.Size {
			return fmt.Errorf("%q is not a SHA-256 fingerprint", f)
		}
		p.cfg.fingerprints = append(p.cfg.fingerprints, [sha256.Size]byte(b))
	}
	return nil
}

func setSeconds(d *time.Duration, args []string) error {
	if len(args) != 1 {
		return errors.New("needs a number of seconds")
	}
	n, err := strconv.Atoi(args[0])
	if err != nil || n < 0 || n > 86400 {
		return fmt.Errorf("bad number of seconds %q", args[0])
	}
	*d = time.Duration(n) * time.Second
	return nil
}

func parseCompress(args []string) (compression, error) {
	alg := ""
	if len(args) > 0 {
		alg = args[0]
	}
	switch alg {
	case "", "stub":
		return compStub, nil
	case "stub-v2":
		return compStubV2, nil
	case "lzo":
		return compLZO, nil
	default:
		return 0, fmt.Errorf("compress %s is not supported", alg)
	}
}

func (p *parser) block(tag, body string) error {
	if msg, ok := rejected[tag]; ok {
		return fmt.Errorf("<%s>: %s", tag, msg)
	}
	switch tag {
	case "ca", "cert", "key", "extra-certs", "tls-auth", "tls-crypt":
		p.blocks[tag] = body
	case "auth-user-pass":
		lines := strings.Split(strings.TrimSpace(body), "\n")
		if p.cfg.username == "" {
			p.cfg.username = strings.TrimSpace(lines[0])
			if len(lines) > 1 {
				p.cfg.password = strings.TrimSpace(lines[1])
			}
		}
		p.cfg.authUserPass = true
	case "peer-fingerprint":
		return p.fingerprints(body)
	default:
		p.cfg.Ignored = append(p.cfg.Ignored, "<"+tag+">")
	}
	return nil
}

func (p *parser) finish() error {
	cfg := p.cfg
	for name := range p.inline {
		if _, ok := p.blocks[name]; !ok {
			return fmt.Errorf("%s [inline] has no <%s> block", name, name)
		}
	}

	for _, args := range p.remotes {
		r := Remote{Host: args[0], Port: p.port}
		proto := p.proto
		if len(args) > 1 {
			r.Port = args[1]
		}
		if len(args) > 2 {
			proto = args[2]
		}
		n, err := strconv.Atoi(r.Port)
		if err != nil || n < 1 || n > 65535 {
			return fmt.Errorf("remote %s: bad port %q", r.Host, r.Port)
		}
		r.Network, err = network(proto)
		if err != nil {
			return fmt.Errorf("remote %s: %w", r.Host, err)
		}
		cfg.Remotes = append(cfg.Remotes, r)
	}
	if len(cfg.Remotes) == 0 {
		return errors.New("no remote")
	}

	if ca, ok := p.blocks["ca"]; ok {
		cfg.ca = x509.NewCertPool()
		if !cfg.ca.AppendCertsFromPEM([]byte(ca)) {
			return errors.New("<ca> has no certificate")
		}
	}
	if cfg.ca == nil && len(cfg.fingerprints) == 0 {
		return errors.New("no <ca> to verify the server with")
	}

	certPEM, hasCert := p.blocks["cert"]
	keyPEM, hasKey := p.blocks["key"]
	switch {
	case hasCert != hasKey:
		return errors.New("<cert> and <key> go together")
	case hasCert:
		if strings.Contains(keyPEM, "ENCRYPTED") {
			return errors.New("<key> is encrypted; give the key without a passphrase")
		}
		pair, err := tls.X509KeyPair([]byte(certPEM+p.blocks["extra-certs"]), []byte(keyPEM))
		if err != nil {
			return fmt.Errorf("<cert> and <key>: %w", err)
		}
		cfg.cert = &pair
	case !cfg.authUserPass:
		return errors.New("no <cert> and <key>, and no auth-user-pass")
	}
	if cfg.authUserPass && cfg.username == "" {
		return errors.New("auth-user-pass needs a username and password")
	}

	if b, ok := p.blocks["tls-auth"]; ok {
		k, err := parseStaticKey(b)
		if err != nil {
			return fmt.Errorf("<tls-auth>: %w", err)
		}
		cfg.tlsAuth = k
	}
	if b, ok := p.blocks["tls-crypt"]; ok {
		k, err := parseStaticKey(b)
		if err != nil {
			return fmt.Errorf("<tls-crypt>: %w", err)
		}
		cfg.tlsCrypt = k
	}
	if cfg.tlsAuth != nil && cfg.tlsCrypt != nil {
		return errors.New("tls-auth and tls-crypt can't be used together")
	}

	announce := p.ciphers
	if announce == nil {
		announce = defaultDataCiphers
	}
	if p.cipher != "" && !slices.Contains(announce, p.cipher) {
		// OpenVPN 2.5 added cipher to the list too, which old configurations
		// that set only cipher rely on.
		announce = append(slices.Clone(announce), p.cipher)
	}
	for _, c := range announce {
		if _, ok := dataCipherSpecs[c]; ok && !slices.Contains(cfg.dataCiphers, c) {
			cfg.dataCiphers = append(cfg.dataCiphers, c)
		}
	}
	if len(cfg.dataCiphers) == 0 {
		return fmt.Errorf("none of the data ciphers %s is supported", strings.Join(announce, ":"))
	}
	cfg.fallback = cmp.Or(p.fallback, p.cipher)
	if _, ok := dataCipherSpecs[cfg.fallback]; !ok {
		cfg.fallback = "" // such as BF-CBC: a server that pushes no cipher can't be used
	}
	return nil
}

func network(proto string) (string, error) {
	switch proto {
	case "udp", "udp4", "udp6":
		return proto, nil
	case "tcp", "tcp-client":
		return "tcp", nil
	case "tcp4", "tcp4-client":
		return "tcp4", nil
	case "tcp6", "tcp6-client":
		return "tcp6", nil
	}
	return "", fmt.Errorf("protocol %q is not supported", proto)
}

// parseStaticKey reads a key in the OpenVPN static key format: 256 bytes in
// hex between the BEGIN and END lines.
func parseStaticKey(s string) ([]byte, error) {
	const begin, end = "-----BEGIN OpenVPN Static key V1-----", "-----END OpenVPN Static key V1-----"
	_, rest, ok := strings.Cut(s, begin)
	if !ok {
		return nil, errors.New("no OpenVPN static key")
	}
	body, _, ok := strings.Cut(rest, end)
	if !ok {
		return nil, errors.New("the static key has no END line")
	}
	key, err := hex.DecodeString(strings.Join(strings.Fields(body), ""))
	if err != nil {
		return nil, fmt.Errorf("the static key is not hex: %w", err)
	}
	if len(key) != 256 {
		return nil, fmt.Errorf("the static key has %d bytes, not 256", len(key))
	}
	return key, nil
}

// verifyPeer checks the server's certificate as OpenVPN does: against <ca>
// and any peer-fingerprint, never against a host name, and with the key usage
// and name checks the configuration asks for.
func (cfg *Config) verifyPeer(certs []*x509.Certificate) error {
	if len(certs) == 0 {
		return errors.New("the server sent no certificate")
	}
	leaf := certs[0]
	if len(cfg.fingerprints) > 0 && !slices.Contains(cfg.fingerprints, sha256.Sum256(leaf.Raw)) {
		return errors.New("the server's certificate matches no peer-fingerprint")
	}
	if cfg.ca != nil {
		inter := x509.NewCertPool()
		for _, c := range certs[1:] {
			inter.AddCert(c)
		}
		opts := x509.VerifyOptions{Roots: cfg.ca, Intermediates: inter, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageAny}}
		if _, err := leaf.Verify(opts); err != nil {
			return fmt.Errorf("the server's certificate: %w", err)
		}
	}
	if cfg.remoteCertTLS {
		if leaf.KeyUsage == 0 || !slices.Contains(leaf.ExtKeyUsage, x509.ExtKeyUsageServerAuth) {
			return errors.New("remote-cert-tls server: the server's certificate is not for TLS servers")
		}
	}
	if cfg.verifyName != "" {
		cn := leaf.Subject.CommonName
		ok := false
		switch cfg.verifyType {
		case "name":
			ok = cn == cfg.verifyName
		case "name-prefix":
			ok = strings.HasPrefix(cn, cfg.verifyName)
		default:
			ok = subjectString(leaf) == cfg.verifyName
		}
		if !ok {
			return fmt.Errorf("verify-x509-name: the server's certificate is for %q", subjectString(leaf))
		}
	}
	return nil
}

// subjectString renders a subject as the manual writes it:
// "C=KG, ST=NA, L=Bishkek, CN=Server-1".
func subjectString(c *x509.Certificate) string {
	names := map[string]string{
		"2.5.4.6": "C", "2.5.4.8": "ST", "2.5.4.7": "L", "2.5.4.10": "O", "2.5.4.11": "OU",
		"2.5.4.3": "CN", "2.5.4.5": "serialNumber", "1.2.840.113549.1.9.1": "emailAddress",
	}
	var parts []string
	for _, n := range c.Subject.Names {
		key := n.Type.String()
		if short, ok := names[key]; ok {
			key = short
		}
		parts = append(parts, fmt.Sprintf("%s=%v", key, n.Value))
	}
	return strings.Join(parts, ", ")
}
