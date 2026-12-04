package ctfd_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yorukot/centrum/backend/internal/competition/provider"
	"github.com/yorukot/centrum/backend/internal/competition/provider/ctfd"
	"github.com/yorukot/centrum/backend/internal/domain"
)

// The fakes listen on 127.0.0.1, so the other tests allow loopback.
var loopbackOK = provider.Network{AllowPrivate: true}

func TestIsPublic(t *testing.T) {
	for addr, want := range map[string]bool{
		"8.8.8.8": true, "1.1.1.1": true, "2606:4700:4700::1111": true, "203.0.114.1": true,
		"127.0.0.1": false, "127.1.2.3": false, "::1": false, "0.0.0.0": false, "::": false,
		"10.1.2.3": false, "172.16.0.1": false, "172.31.255.255": false, "192.168.1.1": false,
		"169.254.169.254": false, "fe80::1": false, "fd00::1": false, "fc00::1": false,
		"100.64.0.1": false, "100.127.255.255": false, "224.0.0.1": false, "ff02::1": false,
		"255.255.255.255": false, "240.0.0.1": false, "198.18.0.1": false,
		"::ffff:127.0.0.1": false, "::ffff:169.254.169.254": false, "::ffff:8.8.8.8": true,
		"64:ff9b::a9fe:a9fe": false, "64:ff9b::808:808": true, "2002:7f00:1::": false,
	} {
		if got := provider.IsPublic(netip.MustParseAddr(addr)); got != want {
			t.Errorf("IsPublic(%s) = %v, want %v", addr, got, want)
		}
	}
	n := provider.Network{Allowed: []netip.Prefix{netip.MustParsePrefix("10.1.2.0/24")}}
	if n.Check(netip.MustParseAddr("10.1.2.7")) != nil || n.Check(netip.MustParseAddr("10.1.3.7")) == nil {
		t.Fatal("allowed networks")
	}
}

// front serves the fake CTFd through wrap (which may answer itself).
func front(t *testing.T, wrap func(w http.ResponseWriter, r *http.Request, next http.Handler)) string {
	t.Helper()
	fake, _ := newFake(t)
	next := fake.Config.Handler
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { wrap(w, r, next) }))
	t.Cleanup(srv.Close)
	return srv.URL
}

func adapterFor(t *testing.T, base string, n provider.Network) *ctfd.Adapter {
	t.Helper()
	a, err := ctfd.NewAdapter(provider.Config{Network: n, BaseURL: base, AuthMode: domain.AuthModeToken,
		Credentials: provider.Credentials{Token: "test-token"}, VerifyTLS: true, RequestTimeout: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func blocked(t *testing.T, err error) {
	t.Helper()
	pe := provider.AsError(err)
	if pe == nil || pe.Kind != provider.ErrUnreachable || !errors.Is(err, provider.ErrBlockedAddress) {
		t.Fatalf("want a blocked-address error, got %v", err)
	}
	if strings.Contains(pe.Error(), "127.0.0.1") || strings.Contains(pe.Error(), "169.254") {
		t.Fatalf("the message names the address: %v", pe.Error())
	}
}

func TestPrivateTargetsBlockedByDefault(t *testing.T) {
	var hits atomic.Int32
	url := front(t, func(w http.ResponseWriter, r *http.Request, next http.Handler) { hits.Add(1); next.ServeHTTP(w, r) })

	for _, base := range []string{url, "http://169.254.169.254", "http://[::1]:9", "http://localhost:9", "http://100.100.100.200"} {
		a := adapterFor(t, base, provider.Network{})
		start := time.Now()
		_, err := a.GetCompetition(context.Background())
		blocked(t, err)
		if time.Since(start) > time.Second {
			t.Fatalf("%s: blocked addresses must not be retried (%s)", base, time.Since(start))
		}
	}
	if hits.Load() != 0 {
		t.Fatalf("the loopback fake received %d requests", hits.Load())
	}

	// CENTRUM_PROVIDER_ALLOW_PRIVATE and CENTRUM_PROVIDER_ALLOWED_NETWORKS open it.
	for _, n := range []provider.Network{{AllowPrivate: true}, {Allowed: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}}} {
		if _, err := adapterFor(t, url, n).GetCompetition(context.Background()); err != nil {
			t.Fatalf("%+v: %v", n, err)
		}
	}
}

func TestRedirectToPrivateAddressBlocked(t *testing.T) {
	// The provider (allowed: 127.0.0.1) redirects to 127.0.0.2, which is not.
	url := front(t, func(w http.ResponseWriter, r *http.Request, next http.Handler) {
		if strings.HasPrefix(r.URL.Path, "/files/") {
			http.Redirect(w, r, "http://127.0.0.2:9/latest/meta-data/", http.StatusFound)
			return
		}
		next.ServeHTTP(w, r)
	})
	a := adapterFor(t, url, provider.Network{Allowed: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}})
	_, _, err := a.OpenFile(context.Background(), provider.FileRef{URL: "/files/abc/x.bin"})
	blocked(t, err)
}

func TestFileURLsStayOnTheProviderAndCredentialsDoNotLeave(t *testing.T) {
	// "elsewhere" stands for external storage (another origin: another port).
	var leaked atomic.Value
	leaked.Store("")
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h := r.Header.Get("Authorization") + r.Header.Get("Cookie"); h != "" {
			leaked.Store(h)
		}
		_, _ = io.WriteString(w, "file body")
	}))
	t.Cleanup(elsewhere.Close)

	url := front(t, func(w http.ResponseWriter, r *http.Request, next http.Handler) {
		if strings.HasPrefix(r.URL.Path, "/files/") {
			http.SetCookie(w, &http.Cookie{Name: "session", Value: "provider-session"})
			http.Redirect(w, r, elsewhere.URL+"/bucket/x.bin", http.StatusFound)
			return
		}
		next.ServeHTTP(w, r)
	})
	a := adapterFor(t, url, loopbackOK)

	// A file URL on another host is refused without a request.
	if _, _, err := a.OpenFile(context.Background(), provider.FileRef{URL: elsewhere.URL + "/direct.bin"}); err == nil ||
		provider.KindOf(err) != provider.ErrBadResponse {
		t.Fatalf("file URL on another host: %v", err)
	}
	if leaked.Load() != "" {
		t.Fatal("credentials sent to another host")
	}

	// A redirect from the provider to external storage is followed, without credentials.
	body, _, err := a.OpenFile(context.Background(), provider.FileRef{URL: "/files/abc/x.bin"})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(body)
	body.Close()
	if string(b) != "file body" {
		t.Fatalf("body %q", b)
	}
	if got := leaked.Load().(string); got != "" {
		t.Fatalf("credentials followed the redirect to another origin: %q", got)
	}
}
