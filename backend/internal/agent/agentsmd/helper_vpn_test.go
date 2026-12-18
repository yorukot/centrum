package agentsmd_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yorukot/centrum/backend/internal/agent/agentsmd"
)

// The helper's vpn commands, and fleet up's proxy variables and commands per
// harness, against a fake server, with fake sudo, wg-quick, openvpn and ssh on
// PATH that log their arguments and check the modes of the files they get.

const (
	helperToken = "tok-very-secret"
	supID       = "0193a5b2-0000-7000-8000-00000000aaaa"
	compID      = "0193a5b2-0000-7000-8000-00000000cccc"
	wgID        = "0193a5b2-0000-7000-8000-000000000001"
	ovpnID      = "0193a5b2-0000-7000-8000-000000000002"
	socksID     = "0193a5b2-0000-7000-8000-000000000003"
	workerID    = "0193a5b2-0000-7000-8000-00000000bbbb"
	codexID     = "0193a5b2-0000-7000-8000-00000000dddd"
)

// Secrets that must never reach the helper's output.
var helperSecrets = []string{helperToken, "WG-PRIVATE-KEY", "ovpn-password", "socks-password", "CERT-BODY"}

// fakes are the fake commands; each logs "name args" to $FAKE_LOG.
var fakes = map[string]string{
	"sudo": `#!/bin/sh
[ "$1" = -n ] || { echo "fake sudo: expected -n" >&2; exit 99; }
shift
if [ -n "$FAKE_SUDO_PASSWORD" ]; then echo "sudo: a password is required" >&2; exit 1; fi
echo "sudo $*" >>"$FAKE_LOG"
exec "$@"
`,
	"wg-quick": `#!/bin/sh
echo "wg-quick $*" >>"$FAKE_LOG"
[ "$(stat -c %a "$2")" = 600 ] || { echo "wg-quick: $2 is not mode 600" >&2; exit 98; }
`,
	"openvpn": `#!/bin/sh
echo "openvpn $*" >>"$FAKE_LOG"
while [ $# -gt 0 ]; do
	case "$1" in
	--config|--auth-user-pass) [ "$(stat -c %a "$2")" = 600 ] || { echo "openvpn: $2 is not mode 600" >&2; exit 98; } ;;
	esac
	shift
done
`,
	"ssh": `#!/bin/sh
echo "ssh $*" >>"$FAKE_LOG"
exit 1
`,
}

// worker is a FleetWorker on baby-sqli.
func worker(id, name, harness, model string) map[string]any {
	return map[string]any{
		"id": id, "name": name, "harness": harness, "model": model, "dir": "baby-sqli/" + name, "window": "baby-sqli",
		"challenge": map[string]any{"id": "c1", "name": "baby-sqli", "competition_id": compID, "competition_name": "ACME CTF"},
	}
}

func helperFleet() map[string]any {
	summary := map[string]any{"endpoint": "vpn.acme.ctf:51820", "username": nil, "addresses": []string{}, "routes": []string{},
		"dns": []string{}, "host_key_fingerprint": nil, "ignored": []string{}}
	tunnel := func(id, name, kind string) map[string]any {
		return map[string]any{"id": id, "name": name, "kind": kind, "competition_id": compID, "competition_name": "ACME CTF",
			"summary": summary, "notes": "", "updated_at": "2026-12-01T10:00:00Z"}
	}
	return map[string]any{
		"supervisor": "overseer", "max_workers_per_window": 8, "windows": []any{},
		"workers": []any{worker(workerID, "claude-1", "claude-code", "claude-opus-5-5"), worker(codexID, "codex-1", "codex", "gpt-5.6-sol (xhigh)")},
		"tunnels": []any{tunnel(wgID, "acme wg", "wireguard"), tunnel(ovpnID, "acme ovpn", "openvpn"), tunnel(socksID, "acme socks", "socks5")},
	}
}

func helperServer(t *testing.T) *httptest.Server {
	t.Helper()
	configs := map[string]map[string]any{
		wgID:    {"conf": "[Interface]\nPrivateKey = WG-PRIVATE-KEY\n"},
		ovpnID:  {"conf": "client\n<ca>\nCERT-BODY\n</ca>\nauth-user-pass\n", "username": "team", "password": "ovpn-password"},
		socksID: {"url": "socks5://team:socks-password@proxy.acme.ctf:1080"},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+helperToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		path := strings.TrimPrefix(r.URL.Path, "/api/v1")
		switch {
		case path == "/me/fleet":
			_ = json.NewEncoder(w).Encode(helperFleet())
		case strings.HasPrefix(path, "/me/fleet/tunnels/"):
			id := strings.TrimPrefix(path, "/me/fleet/tunnels/")
			cfg, ok := configs[id]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			out := map[string]any{"conf": nil, "username": nil, "password": nil, "url": nil, "private_key": nil, "host_key": nil}
			for k, v := range cfg {
				out[k] = v
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "config": out})
		case path == "/me/fleet/workers/"+workerID+"/agents-md" || path == "/me/fleet/workers/"+codexID+"/agents-md":
			name := map[string]string{workerID: "claude-1", codexID: "codex-1"}[strings.Split(path, "/")[4]]
			_ = json.NewEncoder(w).Encode(map[string]any{"dir": "baby-sqli/" + name, "content": "# worker\n",
				"env_file": "CENTRUM_URL=x\nCENTRUM_TOKEN=worker-token\n"})
		case strings.HasSuffix(path, "/health"):
			_, _ = w.Write([]byte(`{}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

type helperEnv struct {
	dir, log string
	env      []string
}

func newHelper(t *testing.T) helperEnv {
	t.Helper()
	for _, tool := range []string{"bash", "jq", "curl", "stat"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
	if out, err := exec.Command("stat", "-c", "%a", "/").Output(); err != nil || strings.TrimSpace(string(out)) == "" {
		t.Skip("stat -c is not GNU stat")
	}
	srv := helperServer(t)
	dir, bin := t.TempDir(), t.TempDir()
	write := func(path, content string, mode os.FileMode) {
		if err := os.WriteFile(path, []byte(content), mode); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(dir, "centrum"), agentsmd.Script, 0o755)
	write(filepath.Join(dir, "centrum.env"), fmt.Sprintf("CENTRUM_URL=%s/api/v1\nCENTRUM_TOKEN=%s\nCENTRUM_AGENT=overseer\nCENTRUM_AGENT_ID=%s\n",
		srv.URL, helperToken, supID), 0o600)
	for name, script := range fakes {
		write(filepath.Join(bin, name), script, 0o755)
	}
	log := filepath.Join(t.TempDir(), "log")
	write(log, "", 0o600)
	env := []string{"PATH=" + bin + ":" + os.Getenv("PATH"), "HOME=" + t.TempDir(), "FAKE_LOG=" + log, "LC_ALL=C"}
	return helperEnv{dir: dir, log: log, env: env}
}

// run runs the helper; it returns its combined output and exit code.
func (h helperEnv) run(t *testing.T, extraEnv []string, args ...string) (string, int) {
	t.Helper()
	cmd := exec.Command("bash", append([]string{filepath.Join(h.dir, "centrum")}, args...)...)
	cmd.Dir = h.dir
	cmd.Env = append(append([]string{}, h.env...), extraEnv...)
	out, err := cmd.CombinedOutput()
	code := 0
	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		code = exitErr.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	for _, s := range helperSecrets {
		if strings.Contains(string(out), s) {
			t.Fatalf("the helper printed a secret (%s):\n%s", s, out)
		}
	}
	return string(out), code
}

func (h helperEnv) logged(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(h.log)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func mode(t *testing.T, path string) os.FileMode {
	t.Helper()
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return st.Mode().Perm()
}

func TestHelperVPNUp(t *testing.T) {
	h := newHelper(t)
	out, code := h.run(t, nil, "vpn", "up")
	if code != 0 {
		t.Fatalf("vpn up: exit %d\n%s", code, out)
	}
	vpn := filepath.Join(h.dir, "vpn")
	wg, ovpn, socks := filepath.Join(vpn, "ctm000000000001"), filepath.Join(vpn, "ctm000000000002"), filepath.Join(vpn, "ctm000000000003")
	log := h.logged(t)
	for _, want := range []string{
		"sudo wg-quick up " + wg + ".conf",
		"openvpn --config " + ovpn + ".ovpn --script-security 1 --daemon centrum-ctm000000000002 --writepid " + ovpn +
			".pid --log " + ovpn + ".log --auth-user-pass " + ovpn + ".auth",
	} {
		if !strings.Contains(log, want) {
			t.Errorf("commands run:\n%s\nwant %q", log, want)
		}
	}
	if mode(t, vpn) != 0o700 {
		t.Errorf("vpn/ is mode %o", mode(t, vpn))
	}
	for _, f := range []string{wg + ".conf", ovpn + ".ovpn", ovpn + ".auth", socks + ".url", wg + ".meta"} {
		if m := mode(t, f); m != 0o600 {
			t.Errorf("%s is mode %o", f, m)
		}
	}
	if b, _ := os.ReadFile(ovpn + ".auth"); string(b) != "team\novpn-password\n" {
		t.Errorf("auth file = %q", b)
	}
	if b, _ := os.ReadFile(socks + ".url"); string(b) != "socks5h://team:socks-password@proxy.acme.ctf:1080\n" {
		t.Errorf("proxy URL = %q", b)
	}
	if !strings.Contains(out, "up acme socks (socks5): for the workers of ACME CTF") {
		t.Errorf("output:\n%s", out)
	}

	out, code = h.run(t, nil, "vpn", "down", "acme socks")
	if code != 0 || !strings.Contains(out, "down acme socks (socks5)") {
		t.Fatalf("vpn down: exit %d\n%s", code, out)
	}
	if _, err := os.Stat(socks + ".url"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("vpn down left the proxy URL: %v", err)
	}
}

func TestHelperVPNSudoPassword(t *testing.T) {
	h := newHelper(t)
	out, code := h.run(t, []string{"FAKE_SUDO_PASSWORD=1"}, "vpn", "up", "acme wg")
	if code != 3 {
		t.Fatalf("exit %d, want 3\n%s", code, out)
	}
	want := "sudo wg-quick up " + filepath.Join(h.dir, "vpn", "ctm000000000001.conf")
	if !strings.Contains(out, "Ask your user to run:") || !strings.Contains(out, want) {
		t.Fatalf("output:\n%s\nwant the command %q", out, want)
	}
}

func TestHelperFleetUpProxy(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux is not installed")
	}
	h := newHelper(t)
	if out, code := h.run(t, nil, "vpn", "up", "acme socks"); code != 0 {
		t.Fatalf("vpn up: exit %d\n%s", code, out)
	}
	sock := "centrum-test-" + filepath.Base(h.dir)
	t.Cleanup(func() { _ = exec.Command("tmux", "-L", sock, "kill-server").Run() })
	out, code := h.run(t, []string{"CENTRUM_TMUX_SOCKET=" + sock, "TMUX="}, "fleet", "up", "--run", "env > env.txt; sleep 30")
	if code != 0 {
		t.Fatalf("fleet up: exit %d\n%s", code, out)
	}
	envFile := filepath.Join(h.dir, "baby-sqli", "claude-1", "env.txt")
	var env string
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if b, err := os.ReadFile(envFile); err == nil && strings.Contains(string(b), "no_proxy=") {
			env = string(b)
			break
		}
	}
	for _, want := range []string{"ALL_PROXY=socks5h://team:socks-password@proxy.acme.ctf:1080\n",
		"HTTPS_PROXY=socks5h://team:socks-password@proxy.acme.ctf:1080\n", "NO_PROXY=localhost,127.0.0.1,::1,127.0.0.1\n"} {
		if !strings.Contains(env, want) {
			t.Fatalf("the pane's environment:\n%s\nwant %q", env, want)
		}
	}
}

// fleet up --run HARNESS=CMD launches each worker with its harness's command,
// with bash, and its model and effort level in $CENTRUM_MODEL and
// $CENTRUM_EFFORT; a worker whose harness has no --run is skipped.
func TestHelperFleetUpHarnesses(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux is not installed")
	}
	h := newHelper(t)
	sock := "centrum-test-" + filepath.Base(h.dir)
	t.Cleanup(func() { _ = exec.Command("tmux", "-L", sock, "kill-server").Run() })
	env := []string{"CENTRUM_TMUX_SOCKET=" + sock, "TMUX="}
	cmd := func(tag string) string {
		return `printf '[%s]' ` + tag + ` "$CENTRUM_MODEL" ${CENTRUM_EFFORT:+--effort "$CENTRUM_EFFORT"} > args.txt; sleep 30`
	}
	out, code := h.run(t, env, "fleet", "up", "--run", "claude-code="+cmd("claude"))
	if code != 0 || !strings.Contains(out, "launched claude-1") || !strings.Contains(out, "skipped codex-1: no --run for its harness codex") {
		t.Fatalf("fleet up with Claude Code's command only: exit %d\n%s", code, out)
	}
	out, code = h.run(t, env, "fleet", "up", "--run", "claude-code="+cmd("claude"), "--run", "codex="+cmd("codex"))
	if code != 0 || !strings.Contains(out, "skipped claude-1: running") || !strings.Contains(out, "launched codex-1") {
		t.Fatalf("fleet up with both commands: exit %d\n%s", code, out)
	}
	for name, want := range map[string]string{"claude-1": "[claude][claude-opus-5-5]", "codex-1": "[codex][gpt-5.6-sol][--effort][xhigh]"} {
		file := filepath.Join(h.dir, "baby-sqli", name, "args.txt")
		var got string
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline) && got == ""; time.Sleep(50 * time.Millisecond) {
			b, _ := os.ReadFile(file)
			got = string(b)
		}
		if got != want {
			t.Errorf("%s ran with %q, want %q", name, got, want)
		}
	}
}
