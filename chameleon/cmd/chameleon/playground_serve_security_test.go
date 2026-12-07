package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPlaygroundDefaultAddrIsLoopback(t *testing.T) {
	if f := playgroundSQLServeCmd.Flags().Lookup("addr"); f == nil || f.DefValue != "127.0.0.1:8090" {
		t.Fatalf("default --addr = %v, want 127.0.0.1:8090", f)
	}
	ok, err := playgroundAddrIsLoopback(playgroundDefaultAddr)
	if err != nil || !ok {
		t.Fatalf("default address must be loopback, got %v, %v", ok, err)
	}
}

func TestPlaygroundAddrIsLoopback(t *testing.T) {
	cases := map[string]bool{
		"127.0.0.1:8090": true,
		"127.1.2.3:80":   true,
		"[::1]:8090":     true,
		"localhost:8090": true,
		"LOCALHOST:1":    true,
		":8090":          false, // no host: every interface
		"0.0.0.0:8090":   false,
		"[::]:8090":      false,
		"192.168.1.5:80": false,
		"example.com:80": false,
	}
	for addr, want := range cases {
		got, err := playgroundAddrIsLoopback(addr)
		if err != nil {
			t.Errorf("%q: %v", addr, err)
			continue
		}
		if got != want {
			t.Errorf("%q: loopback = %v, want %v", addr, got, want)
		}
	}
	for _, bad := range []string{"8090", "127.0.0.1", "", "host:"} {
		if bad == "host:" {
			continue // valid syntax, empty port is rejected later by Listen
		}
		if _, err := playgroundAddrIsLoopback(bad); err == nil {
			t.Errorf("%q: expected a syntax error", bad)
		}
	}
}

func TestPreparePlaygroundServerRefusesNonLoopback(t *testing.T) {
	t.Setenv(playgroundTokenEnv, "")
	for _, addr := range []string{":8090", "0.0.0.0:8090", "[::]:8090", "10.0.0.2:8090"} {
		if _, err := preparePlaygroundServer(addr, false); err == nil {
			t.Errorf("%q: expected refusal", addr)
		} else if !strings.Contains(err.Error(), "--allow-non-loopback") {
			t.Errorf("%q: error should name the flag: %v", addr, err)
		}
	}
	plan, err := preparePlaygroundServer("0.0.0.0:8090", true)
	if err != nil || plan.Loopback {
		t.Fatalf("explicit opt-in: plan=%+v err=%v", plan, err)
	}
}

func TestPreparePlaygroundServerToken(t *testing.T) {
	t.Setenv(playgroundTokenEnv, "")
	a, err := preparePlaygroundServer(playgroundDefaultAddr, false)
	if err != nil || !a.TokenGenerated || len(a.Token) < 40 {
		t.Fatalf("generated token: %+v %v", a, err)
	}
	b, _ := preparePlaygroundServer(playgroundDefaultAddr, false)
	if a.Token == b.Token {
		t.Fatal("two runs produced the same token")
	}

	t.Setenv(playgroundTokenEnv, "short")
	if _, err := preparePlaygroundServer(playgroundDefaultAddr, false); err == nil {
		t.Fatal("a short token must be rejected")
	}

	t.Setenv(playgroundTokenEnv, "0123456789abcdef")
	c, err := preparePlaygroundServer(playgroundDefaultAddr, false)
	if err != nil || c.TokenGenerated || c.Token != "0123456789abcdef" {
		t.Fatalf("token from env: %+v %v", c, err)
	}
}

func TestPreparePlaygroundServerHasTimeouts(t *testing.T) {
	t.Setenv(playgroundTokenEnv, "")
	plan, _ := preparePlaygroundServer(playgroundDefaultAddr, false)
	s := plan.Server
	if s.ReadHeaderTimeout == 0 || s.ReadTimeout == 0 || s.WriteTimeout == 0 || s.IdleTimeout == 0 || s.MaxHeaderBytes == 0 {
		t.Fatalf("server limits not set: %+v", s)
	}
}

func TestPlaygroundBearerAuth(t *testing.T) {
	const token = "0123456789abcdef"
	handler := playgroundBearerAuth(newPlaygroundSQLHTTPHandler(), token)
	payload := `{"schema":"entity User { id: uuid primary, name: string, }","query":{"entity":"User"}}`

	do := func(method, path, auth string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(payload))
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)
		return rr
	}

	for name, auth := range map[string]string{
		"missing":       "",
		"wrong":         "Bearer 0123456789abcdeX",
		"prefix only":   "Bearer 0123456789abcde",
		"longer":        "Bearer 0123456789abcdef0",
		"empty bearer":  "Bearer ",
		"other scheme":  "Basic MDEyMzQ1Njc4OWFiY2RlZg==",
		"raw token":     token,
		"bearer no gap": "Bearer" + token,
	} {
		rr := do(http.MethodPost, "/compile", auth)
		if rr.Code != http.StatusUnauthorized {
			t.Errorf("%s: status %d, want 401", name, rr.Code)
		}
		if rr.Header().Get("WWW-Authenticate") == "" {
			t.Errorf("%s: missing WWW-Authenticate", name)
		}
		if strings.Contains(rr.Body.String(), token) {
			t.Errorf("%s: response echoes the token", name)
		}
	}

	if rr := do(http.MethodPost, "/compile", "Bearer "+token); rr.Code != http.StatusOK {
		t.Fatalf("valid token: status %d body=%s", rr.Code, rr.Body.String())
	}
	if rr := do(http.MethodPost, "/compile", "bearer "+token); rr.Code != http.StatusOK {
		t.Fatalf("scheme is case-insensitive: status %d", rr.Code)
	}
	// Auth runs before method checks: no information for unauthenticated callers.
	if rr := do(http.MethodGet, "/compile", ""); rr.Code != http.StatusUnauthorized {
		t.Fatalf("GET /compile without token: status %d, want 401", rr.Code)
	}
	// Unknown paths also need the token.
	if rr := do(http.MethodGet, "/nope", ""); rr.Code != http.StatusUnauthorized {
		t.Fatalf("unknown path without token: status %d, want 401", rr.Code)
	}
	// /healthz is open.
	if rr := do(http.MethodGet, "/healthz", ""); rr.Code != http.StatusOK {
		t.Fatalf("/healthz: status %d, want 200", rr.Code)
	}
}
