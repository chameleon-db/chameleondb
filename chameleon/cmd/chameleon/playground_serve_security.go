package main

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"time"
)

const (
	// playgroundDefaultAddr is loopback only: the server is a developer tool.
	playgroundDefaultAddr = "127.0.0.1:8090"

	// playgroundTokenEnv holds the bearer token when the caller wants to choose
	// it. A token passed as a flag would show up in the process list.
	playgroundTokenEnv = "CHAMELEON_PLAYGROUND_TOKEN"

	playgroundMinTokenLength = 16
)

// playgroundAddrIsLoopback reports whether addr (host:port) listens on the
// loopback interface only. An empty host (":8090"), 0.0.0.0, :: and any other
// address or name are not loopback.
func playgroundAddrIsLoopback(addr string) (bool, error) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false, fmt.Errorf("invalid --addr %q: %w (use host:port, for example 127.0.0.1:8090)", addr, err)
	}
	if host == "" {
		return false, nil
	}
	if strings.EqualFold(host, "localhost") {
		return true, nil
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback(), nil
}

// newPlaygroundToken returns 32 random bytes, base64url encoded.
func newPlaygroundToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("failed to generate token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// playgroundBearerAuth requires "Authorization: Bearer <token>" on every path
// except /healthz. The comparison is constant-time and does not depend on the
// length of the token that was sent. The token is never logged or echoed.
func playgroundBearerAuth(next http.Handler, token string) http.Handler {
	expected := sha256.Sum256([]byte(token))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			next.ServeHTTP(w, r)
			return
		}

		header := r.Header.Get("Authorization")
		const prefix = "Bearer "
		var supplied string
		if len(header) > len(prefix) && strings.EqualFold(header[:len(prefix)], prefix) {
			supplied = strings.TrimSpace(header[len(prefix):])
		}
		got := sha256.Sum256([]byte(supplied))

		if supplied == "" || subtle.ConstantTimeCompare(got[:], expected[:]) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="chameleon-playground"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// playgroundServerPlan is what `playground-sql serve` is going to run.
type playgroundServerPlan struct {
	Server         *http.Server
	Token          string // never printed when it came from the environment
	TokenGenerated bool
	Loopback       bool
}

// preparePlaygroundServer validates the listen address and builds the server.
// A non-loopback address needs allowNonLoopback. The token comes from
// CHAMELEON_PLAYGROUND_TOKEN (at least 16 characters) or is generated.
func preparePlaygroundServer(addr string, allowNonLoopback bool) (*playgroundServerPlan, error) {
	loopback, err := playgroundAddrIsLoopback(addr)
	if err != nil {
		return nil, err
	}
	if !loopback && !allowNonLoopback {
		return nil, fmt.Errorf("refusing to listen on %q: it is not a loopback address. "+
			"The server has no TLS and is meant for local use. Use 127.0.0.1:<port>, "+
			"or pass --allow-non-loopback and put it behind a TLS-terminating reverse proxy", addr)
	}

	token := os.Getenv(playgroundTokenEnv)
	generated := false
	if token == "" {
		token, err = newPlaygroundToken()
		if err != nil {
			return nil, err
		}
		generated = true
	} else if len(token) < playgroundMinTokenLength {
		return nil, fmt.Errorf("%s must have at least %d characters", playgroundTokenEnv, playgroundMinTokenLength)
	}

	srv := &http.Server{
		Addr:              addr,
		Handler:           playgroundBearerAuth(newPlaygroundSQLHTTPHandler(), token),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 16,
	}
	return &playgroundServerPlan{Server: srv, Token: token, TokenGenerated: generated, Loopback: loopback}, nil
}
