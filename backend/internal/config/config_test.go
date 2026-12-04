package config

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"
)

func lookup(m map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
}

func TestFromLookupDefaults(t *testing.T) {
	c, err := FromLookup(lookup(map[string]string{"DATABASE_URL": "postgres://x"}))
	if err != nil {
		t.Fatal(err)
	}
	if c.Addr != ":8080" || c.SyncInterval != time.Minute || c.StaleAfter != 10*time.Minute || c.AllowSignup ||
		c.CookieSecure || c.PublicURL != "http://localhost:5173" || !c.SecretKeyEphemeral || len(c.SecretKey) != 32 {
		t.Fatalf("unexpected defaults: %+v", c)
	}
}

func TestFromLookupOverridesAndErrors(t *testing.T) {
	key := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
	c, err := FromLookup(lookup(map[string]string{
		"DATABASE_URL":          "postgres://x",
		"CENTRUM_ENV":           "production",
		"CENTRUM_PUBLIC_URL":    "https://centrum.example/",
		"CENTRUM_SECRET_KEY":    key,
		"CENTRUM_SYNC_INTERVAL": "30s",
		"CENTRUM_STALE_AFTER":   "5m",
		"CENTRUM_ALLOW_SIGNUP":  "true",
		"CENTRUM_COOKIE_SECURE": "true",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if c.PublicURL != "https://centrum.example" || c.SecretKeyEphemeral || c.SyncInterval != 30*time.Second ||
		c.StaleAfter != 5*time.Minute || !c.AllowSignup || !c.CookieSecure {
		t.Fatalf("unexpected config: %+v", c)
	}

	_, err = FromLookup(lookup(map[string]string{"CENTRUM_ENV": "production", "CENTRUM_SYNC_INTERVAL": "1s", "CENTRUM_ALLOW_SIGNUP": "maybe"}))
	if err == nil {
		t.Fatal("expected errors")
	}
	for _, want := range []string{"DATABASE_URL", "CENTRUM_SECRET_KEY", "CENTRUM_SYNC_INTERVAL", "CENTRUM_ALLOW_SIGNUP"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error does not mention %s: %v", want, err)
		}
	}
}

func TestParseSecretKey(t *testing.T) {
	raw := []byte("0123456789abcdef0123456789abcdef")
	for _, s := range []string{
		"3031323334353637383961626364656630313233343536373839616263646566",
		base64.StdEncoding.EncodeToString(raw),
		base64.RawURLEncoding.EncodeToString(raw),
	} {
		if b, err := ParseSecretKey(s); err != nil || string(b) != string(raw) {
			t.Errorf("ParseSecretKey(%q) = %q, %v", s, b, err)
		}
	}
	if _, err := ParseSecretKey(base64.StdEncoding.EncodeToString([]byte("short"))); err == nil {
		t.Error("short key accepted")
	}
}

func TestProgressThresholds(t *testing.T) {
	c, err := FromLookup(lookup(map[string]string{"DATABASE_URL": "postgres://x"}))
	if err != nil {
		t.Fatal(err)
	}
	if c.StallAfter != 30*time.Minute || c.UnansweredRequestAfter != 10*time.Minute {
		t.Fatalf("defaults: stall %v, request %v", c.StallAfter, c.UnansweredRequestAfter)
	}
	c, err = FromLookup(lookup(map[string]string{"DATABASE_URL": "postgres://x",
		"CENTRUM_STALL_AFTER": "45m", "CENTRUM_UNANSWERED_REQUEST_AFTER": "5m"}))
	if err != nil || c.StallAfter != 45*time.Minute || c.UnansweredRequestAfter != 5*time.Minute {
		t.Fatalf("overrides: %v %v %v", c.StallAfter, c.UnansweredRequestAfter, err)
	}
	_, err = FromLookup(lookup(map[string]string{"DATABASE_URL": "postgres://x", "CENTRUM_STALL_AFTER": "10s"}))
	if err == nil || !strings.Contains(err.Error(), "CENTRUM_STALL_AFTER") {
		t.Fatalf("too small stall threshold accepted: %v", err)
	}
}
