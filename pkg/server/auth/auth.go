// Package auth provides opt-in operator authentication. It registers no routes.
package auth

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	BearerEnv   = "bearer_env"
	ProxyHeader = "proxy_header"
)

type Config struct {
	Mode           string
	Origin         string
	TokenEnv       string
	ExpiresAt      time.Time
	TrustedProxies []netip.Prefix
	IdentityHeader string
	Actors         []string
	Limit          int
	Window         time.Duration
}

type Guard struct {
	config Config
	digest [sha256.Size]byte
	mu     sync.Mutex
	hits   map[string][]time.Time
}

var (
	errInvalid   = errors.New("invalid operator auth configuration")
	identifier   = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.@-]{0,127}$`)
	tokenSyntax  = regexp.MustCompile(`^[a-zA-Z0-9._~+/-]{24,}=*$`)
	headerSyntax = regexp.MustCompile(`(?i)^X-[a-z0-9-]+$`)
)

func New(c Config) (*Guard, error) {
	if c.Limit <= 0 || c.Window <= 0 || !validOrigin(c.Origin) {
		return nil, errInvalid
	}
	g := &Guard{hits: make(map[string][]time.Time)}
	switch c.Mode {
	case BearerEnv:
		token := os.Getenv(c.TokenEnv)
		if !tokenSyntax.MatchString(token) || !time.Now().Before(c.ExpiresAt) {
			return nil, errInvalid
		}
		g.digest = sha256.Sum256([]byte(token))
	case ProxyHeader:
		if !headerSyntax.MatchString(c.IdentityHeader) || strings.HasPrefix(strings.ToLower(c.IdentityHeader), "x-forwarded-") || strings.EqualFold(c.IdentityHeader, "X-Real-IP") || len(c.TrustedProxies) == 0 || len(c.Actors) == 0 {
			return nil, errInvalid
		}
		for _, p := range c.TrustedProxies {
			if !p.IsValid() || p.Bits() == 0 || p != p.Masked() || p.Addr().Is4In6() {
				return nil, errInvalid
			}
		}
		for _, a := range c.Actors {
			if !identifier.MatchString(a) {
				return nil, errInvalid
			}
		}
		c.TrustedProxies = slices.Clone(c.TrustedProxies)
		c.Actors = slices.Clone(c.Actors)
	default:
		return nil, errInvalid
	}
	g.config = c
	return g, nil
}

func validOrigin(origin string) bool {
	u, err := url.Parse(origin)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && origin == "https://"+u.Host && !strings.ContainsAny(u.Host, ", *")
}

// CheckOrigin requires exactly one configured HTTPS origin for a mutation.
func CheckOrigin(r *http.Request, expected string) bool {
	values := r.Header.Values("Origin")
	return validOrigin(expected) && len(values) == 1 && values[0] == expected
}

type actorKey struct{}

// Actor returns the authenticated identity inside a protected handler.
func Actor(ctx context.Context) string {
	a, _ := ctx.Value(actorKey{}).(string)
	return a
}

func (g *Guard) authenticate(r *http.Request, now time.Time) string {
	c := g.config
	switch c.Mode {
	case BearerEnv:
		h := r.Header.Values("Authorization")
		if len(h) != 1 || !now.Before(c.ExpiresAt) {
			return ""
		}
		scheme, value, ok := strings.Cut(h[0], " ")
		if !ok || !strings.EqualFold(scheme, "Bearer") {
			return ""
		}
		digest := sha256.Sum256([]byte(value))
		if subtle.ConstantTimeCompare(digest[:], g.digest[:]) == 1 {
			return "operator"
		}
	case ProxyHeader:
		peer, err := netip.ParseAddrPort(r.RemoteAddr)
		values := r.Header.Values(c.IdentityHeader)
		if err != nil || len(values) != 1 || !slices.Contains(c.Actors, values[0]) {
			return ""
		}
		for _, p := range c.TrustedProxies {
			if p.Contains(peer.Addr().Unmap()) {
				return values[0]
			}
		}
	}
	return ""
}

// Only configured identities can allocate buckets.
func (g *Guard) allow(actor string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := time.Now()
	hits := g.hits[actor]
	for len(hits) > 0 && !hits[0].After(now.Add(-g.config.Window)) {
		hits = hits[1:]
	}
	if len(hits) >= g.config.Limit {
		return false
	}
	g.hits[actor] = append(hits, now)
	return true
}

// Wrap denies access on an unconfigured guard. Unsafe methods require Origin.
func (g *Guard) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if g == nil {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		actor := g.authenticate(r, time.Now())
		if actor == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if len(r.Header.Values("Origin")) > 0 || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
			if !CheckOrigin(r, g.config.Origin) {
				w.WriteHeader(http.StatusForbidden)
				return
			}
		}
		if !g.allow(actor) {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), actorKey{}, actor)))
	})
}
