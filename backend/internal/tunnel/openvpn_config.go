package tunnel

import (
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"

	"github.com/yorukot/centrum/backend/internal/api"
	"github.com/yorukot/centrum/backend/internal/httpapi"
)

// OpenVPN takes an .ovpn with its certificates and keys inline, plus a
// username and password for auth-user-pass. Agent machines run it with
// `sudo openvpn --config F --script-security 1`, as root, so a directive
// that would read or write a file, load code or open a control port is
// refused. --script-security 1 after --config keeps the config's scripts
// from running; openvpn then exits on an up or down script it may not run,
// so script directives are refused too, with that reason. The server's own
// client (internal/tunnel/openvpn) supports a subset of what openvpn does:
// its parser refuses the rest when the server opens the tunnel (openvpn.go).

// ovpnBlocks are the directives that also come as inline blocks
// (<ca>…</ca>); with an argument they name a file.
var ovpnBlocks = map[string]bool{
	"ca": true, "cert": true, "key": true, "extra-certs": true, "pkcs12": true, "tls-auth": true,
	"tls-crypt": true, "tls-crypt-v2": true, "secret": true, "dh": true, "crl-verify": true,
}

const scriptRefused = "runs a script, which openvpn may not run under --script-security 1; remove it"

// ovpnRefused are refused whatever their arguments, with the reason.
var ovpnRefused = map[string]string{
	"plugin":                "loads code into openvpn",
	"fragment":              "is not supported",
	"config":                "reads another file",
	"log":                   "writes a file",
	"log-append":            "writes a file",
	"status":                "writes a file",
	"writepid":              "writes a file",
	"replay-persist":        "writes a file",
	"tls-export-cert":       "writes files",
	"tmp-dir":               "names a directory",
	"cd":                    "names a directory",
	"chroot":                "names a directory",
	"iproute":               "runs a command",
	"management":            "opens a control port",
	"askpass":               "reads a file",
	"auth-user-pass-verify": "is a server directive",
	"up":                    scriptRefused,
	"down":                  scriptRefused,
	"route-up":              scriptRefused,
	"route-pre-down":        scriptRefused,
	"ipchange":              scriptRefused,
	"tls-verify":            scriptRefused,
	"learn-address":         scriptRefused,
	"client-connect":        scriptRefused,
	"client-disconnect":     scriptRefused,
	"http-proxy-user-pass":  "reads a file",
}

// ovpnUsed are the directives agent machines' openvpn and the server's
// client both use; any other is listed as ignored.
var ovpnUsed = map[string]bool{
	"client": true, "tls-client": true, "pull": true, "dev": true, "dev-type": true, "proto": true, "remote": true,
	"port": true, "rport": true, "nobind": true, "persist-key": true, "persist-tun": true, "resolv-retry": true,
	"remote-random": true, "cipher": true, "data-ciphers": true, "data-ciphers-fallback": true, "ncp-ciphers": true,
	"auth": true, "key-direction": true, "remote-cert-tls": true, "verify-x509-name": true, "tls-version-min": true,
	"tls-version-max": true, "tls-cipher": true, "tls-ciphersuites": true, "verb": true, "mute": true,
	"mute-replay-warnings": true, "ping": true, "ping-restart": true, "ping-exit": true, "keepalive": true,
	"reneg-sec": true, "tun-mtu": true, "mssfix": true, "comp-lzo": true, "compress": true, "allow-compression": true,
	"explicit-exit-notify": true, "auth-nocache": true, "auth-retry": true, "route": true, "route-nopull": true,
	"redirect-gateway": true, "dhcp-option": true, "connect-retry": true, "connect-retry-max": true,
	"server-poll-timeout": true, "hand-window": true, "float": true, "auth-user-pass": true, "script-security": true,
	"http-proxy": true, "socks-proxy": true,
}

// ovpnFacts are what validation reads from an .ovpn.
type ovpnFacts struct {
	remote         string // the first remote's host:port
	authUserPass   bool
	hasCA, hasCert bool
	hasKey, pkcs12 bool
	routes, dns    []string
	ignored        []string
}

// ovpnArgs splits a directive line into words; "double" and 'single' quotes
// group words, as openvpn reads them.
func ovpnArgs(line string) []string {
	var out []string
	var cur strings.Builder
	in, quote := false, byte(0)
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case quote != 0 && c == quote:
			quote = 0
		case quote == 0 && (c == '"' || c == '\''):
			quote, in = c, true
		case quote == 0 && (c == ' ' || c == '\t'):
			if in {
				out = append(out, cur.String())
				cur.Reset()
				in = false
			}
		case quote != '\'' && c == '\\' && i+1 < len(line):
			i++
			cur.WriteByte(line[i])
			in = true
		default:
			cur.WriteByte(c)
			in = true
		}
	}
	if in {
		out = append(out, cur.String())
	}
	return out
}

// parseOpenVPN reads an .ovpn; each problem is one message.
func parseOpenVPN(text string) (ovpnFacts, []string) {
	var f ovpnFacts
	var problems []string
	bad := func(line int, format string, args ...any) {
		problems = append(problems, fmt.Sprintf("line %d: ", line)+fmt.Sprintf(format, args...))
	}
	port := "1194"
	var remoteHost, remotePort string
	block := "" // inside <block>
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for i, raw := range lines {
		n := i + 1
		line := strings.TrimSpace(raw)
		if block != "" {
			if strings.EqualFold(line, "</"+block+">") {
				block = ""
			}
			continue
		}
		if line == "" || line[0] == '#' || line[0] == ';' {
			continue
		}
		if strings.HasPrefix(line, "<") && strings.HasSuffix(line, ">") && !strings.HasPrefix(line, "</") {
			block = strings.ToLower(line[1 : len(line)-1])
			switch {
			case ovpnBlocks[block]:
				switch block {
				case "ca":
					f.hasCA = true
				case "cert":
					f.hasCert = true
				case "key":
					f.hasKey = true
				case "pkcs12":
					f.pkcs12 = true
				}
			case block == "auth-user-pass":
				bad(n, "<auth-user-pass> is refused: put the username and password in their fields")
			case block == "connection":
				bad(n, "<connection> blocks are not supported: use remote lines")
			default:
				bad(n, "unknown block <%s>", block)
			}
			continue
		}
		args := ovpnArgs(line)
		name := strings.ToLower(strings.TrimPrefix(args[0], "--"))
		args = args[1:]
		if why, refused := ovpnRefused[name]; refused {
			bad(n, "%s is refused: it %s", name, why)
			continue
		}
		if ovpnBlocks[name] {
			if len(args) > 0 && args[0] != "[inline]" && args[0] != "[[inline]]" {
				bad(n, "%s names a file: paste it inline as <%s>…</%s>", name, name, name)
			}
			continue
		}
		switch name {
		case "dev", "dev-type":
			if len(args) > 0 && strings.HasPrefix(strings.ToLower(args[0]), "tap") {
				bad(n, "%s tap is refused: only tun is supported", name)
			}
		case "compress":
			if len(args) > 0 && strings.HasPrefix(strings.ToLower(args[0]), "lz4") {
				bad(n, "compress %s is refused: only lzo and stub compression are supported", args[0])
			}
		case "auth-user-pass":
			if len(args) > 0 {
				bad(n, "auth-user-pass names a file: put the username and password in their fields")
			}
			f.authUserPass = true
		case "remote":
			if len(args) == 0 {
				bad(n, "remote needs a host")
			} else if remoteHost == "" {
				remoteHost = args[0]
				if len(args) > 1 {
					remotePort = args[1]
				}
			}
		case "port", "rport":
			if len(args) > 0 {
				port = args[0]
			}
		case "http-proxy", "socks-proxy":
			if len(args) > 2 && args[2] != "auto" && args[2] != "auto-nct" {
				bad(n, "%s names a file of credentials, which is refused", name)
			}
		case "route":
			if r, ok := ovpnRoute(args); ok {
				f.routes = append(f.routes, r)
			}
		case "redirect-gateway":
			f.routes = append(f.routes, "0.0.0.0/0")
		case "dhcp-option":
			if len(args) > 1 && strings.EqualFold(args[0], "DNS") {
				if ip, err := netip.ParseAddr(args[1]); err == nil {
					f.dns = append(f.dns, ip.String())
				}
			}
		}
		if !ovpnUsed[name] && !slices.Contains(f.ignored, name) {
			f.ignored = append(f.ignored, name)
		}
	}
	if block != "" {
		problems = append(problems, fmt.Sprintf("<%s> is not closed", block))
	}
	if remoteHost == "" {
		problems = append(problems, "needs a remote")
	} else {
		if remotePort == "" {
			remotePort = port
		}
		f.remote = net.JoinHostPort(remoteHost, remotePort)
		if _, _, ok := hostPort(f.remote); !ok {
			problems = append(problems, "the remote must be a host and a port")
		}
	}
	if !f.hasCA && !f.pkcs12 {
		problems = append(problems, "needs the CA certificate inline as <ca>…</ca>")
	}
	if f.hasCert != f.hasKey {
		problems = append(problems, "needs both <cert> and <key>, or neither")
	}
	if !f.hasCert && !f.pkcs12 && !f.authUserPass {
		problems = append(problems, "needs a client certificate (<cert> and <key>) or auth-user-pass")
	}
	return f, problems
}

// ovpnRoute is "route network [netmask]" as a prefix.
func ovpnRoute(args []string) (string, bool) {
	if len(args) == 0 {
		return "", false
	}
	ip, err := netip.ParseAddr(args[0])
	if err != nil || !ip.Is4() {
		return "", false // a name, or vpn_gateway and the like
	}
	bits := 32
	if len(args) > 1 {
		mask := net.ParseIP(args[1]).To4()
		if mask == nil {
			return "", false
		}
		ones, size := net.IPMask(mask).Size()
		if size == 0 {
			return "", false
		}
		bits = ones
	}
	p, err := ip.Prefix(bits)
	return p.String(), err == nil
}

func validateOpenVPN(v *httpapi.Validator, prefix string, cfg Config) api.TunnelSummary {
	s := emptySummary()
	if strings.TrimSpace(cfg.Conf) == "" {
		v.Add(prefix+"conf", "is required")
		return s
	}
	f, problems := parseOpenVPN(cfg.Conf)
	for _, p := range problems {
		v.Add(prefix+"conf", p)
	}
	switch {
	case f.authUserPass:
		v.Check(cfg.Username != "", prefix+"username", "is required: the .ovpn has auth-user-pass")
		v.Check(cfg.Password != "", prefix+"password", "is required: the .ovpn has auth-user-pass")
	case cfg.Username != "" || cfg.Password != "":
		v.Add(prefix+"username", "is not used: the .ovpn has no auth-user-pass")
	}
	s.Endpoint = f.remote
	if cfg.Username != "" {
		name := cfg.Username
		s.Username = &name
	}
	s.Routes = append(s.Routes, f.routes...)
	s.DNS = append(s.DNS, f.dns...)
	s.Ignored = append(s.Ignored, f.ignored...)
	return s
}
