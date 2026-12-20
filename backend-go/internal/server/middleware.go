package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/paul-wtf/linkhop/backend-go/internal/apperr"
	"github.com/paul-wtf/linkhop/backend-go/internal/logging"
	"github.com/paul-wtf/linkhop/backend-go/internal/models"
)

// proxyTrust mirrors uvicorn's --forwarded-allow-ips: addresses, networks, "*" for every peer, and anything else as a literal.
type proxyTrust struct {
	all      bool
	prefixes []netip.Prefix
	literals []string
}

func newProxyTrust(entries []string) proxyTrust {
	var p proxyTrust
	for _, e := range entries {
		switch {
		case e == "*":
			p.all = true
		case strings.Contains(e, "/"):
			if prefix, err := netip.ParsePrefix(e); err == nil {
				p.prefixes = append(p.prefixes, prefix.Masked())
			} else {
				p.literals = append(p.literals, e)
			}
		default:
			if addr, err := netip.ParseAddr(e); err == nil {
				p.prefixes = append(p.prefixes, netip.PrefixFrom(addr.Unmap(), addr.Unmap().BitLen()))
			} else {
				p.literals = append(p.literals, e)
			}
		}
	}
	return p
}

func (p proxyTrust) trusts(host string) bool {
	if p.all {
		return true
	}
	if host == "" {
		return false
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return slices.Contains(p.literals, host)
	}
	addr = addr.Unmap()
	return slices.ContainsFunc(p.prefixes, func(prefix netip.Prefix) bool { return prefix.Contains(addr) })
}

func (p proxyTrust) forwardedClient(xff string) string {
	var hosts []string
	for h := range strings.SplitSeq(xff, ",") {
		hosts = append(hosts, strings.TrimSpace(h))
	}
	if !p.all {
		for _, h := range slices.Backward(hosts) {
			if !p.trusts(h) {
				return h
			}
		}
	}
	return hosts[0]
}

type peer struct {
	ip     string
	scheme string
}

type peerKey struct{}

func (s *Server) proxyHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := directPeer(r)
		if s.proxies.trusts(p.ip) {
			if lines := r.Header.Values("X-Forwarded-Proto"); len(lines) > 0 {
				if proto := strings.TrimSpace(lines[len(lines)-1]); proto == "http" || proto == "https" {
					p.scheme = proto
				}
			}
			if xff := r.Header.Values("X-Forwarded-For"); len(xff) > 0 {
				if host := s.proxies.forwardedClient(strings.Join(xff, ",")); host != "" {
					p.ip = host
				}
			}
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), peerKey{}, p)))
	})
}

func directPeer(r *http.Request) peer {
	p := peer{ip: r.RemoteAddr, scheme: "http"}
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		p.ip = host
	}
	if r.TLS != nil {
		p.scheme = "https"
	}
	return p
}

func peerOf(r *http.Request) peer {
	if p, ok := r.Context().Value(peerKey{}).(peer); ok {
		return p
	}
	return directPeer(r)
}

func clientIP(r *http.Request) string {
	return peerOf(r).ip
}

func requestOrigin(r *http.Request) string {
	return peerOf(r).scheme + "://" + r.Host
}

func (s *Server) requestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-ID")
		if !validRequestID(id) {
			var b [8]byte
			_, _ = rand.Read(b[:])
			id = hex.EncodeToString(b[:])
		}
		next.ServeHTTP(w, r.WithContext(logging.WithRequestID(r.Context(), id)))
	})
}

func validRequestID(id string) bool {
	if id == "" || len(id) > 128 {
		return false
	}
	for i := range len(id) {
		if id[i] <= ' ' || id[i] > '~' {
			return false
		}
	}
	return true
}

type responseRecorder struct {
	http.ResponseWriter
	status int
}

func (rec *responseRecorder) WriteHeader(status int) {
	if rec.status == 0 {
		rec.status = status
	}
	rec.ResponseWriter.WriteHeader(status)
}

func (rec *responseRecorder) Write(b []byte) (int, error) {
	if rec.status == 0 {
		rec.status = http.StatusOK
	}
	return rec.ResponseWriter.Write(b)
}

func (rec *responseRecorder) Flush() {
	if rec.status == 0 {
		rec.status = http.StatusOK
	}
	_ = http.NewResponseController(rec.ResponseWriter).Flush()
}

func (rec *responseRecorder) Unwrap() http.ResponseWriter {
	return rec.ResponseWriter
}

func (rec *responseRecorder) started() bool {
	return rec.status != 0
}

func (s *Server) recoverPanics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := &responseRecorder{ResponseWriter: w}
		defer func() {
			v := recover()
			if v == nil {
				return
			}
			if v == http.ErrAbortHandler {
				panic(v)
			}
			s.Logger.ErrorContext(r.Context(), "panic", "method", r.Method, "path", r.URL.Path,
				"panic", fmt.Sprint(v), "stack", string(debug.Stack()))
			if rec.started() {
				// net/http then drops the connection, so a client sees a stream cut short instead of one that ended cleanly.
				panic(http.ErrAbortHandler)
			}
			_ = writeJSON(rec, http.StatusInternalServerError, models.ErrorResponse{
				Error: models.ErrorBody{Code: "server_error", Message: "internal server error"},
			})
		}()
		next.ServeHTTP(rec, r)
	})
}

func (s *Server) accessLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &responseRecorder{ResponseWriter: w}
		defer func() {
			status := rec.status
			if status == 0 {
				status = http.StatusOK
			}
			s.Logger.LogAttrs(r.Context(), slog.LevelInfo, "request",
				slog.String("method", r.Method),
				slog.String("path", r.URL.Path),
				slog.Int("status", status),
				slog.Float64("duration_ms", float64(time.Since(start).Microseconds())/1000),
			)
		}()
		next.ServeHTTP(rec, r)
	})
}

const (
	corsAllowMethods  = "GET, POST"
	corsAllowHeaders  = "Accept, Accept-Language, Content-Language, Content-Type, X-API-Key"
	corsExposeHeaders = "X-RateLimit-Limit, X-RateLimit-Remaining, Retry-After"
	corsMaxAge        = "600"
)

var corsRequestHeaders = []string{"accept", "accept-language", "content-language", "content-type", "x-api-key"}

// corsPolicy reproduces Starlette's CORSMiddleware as main.py configures it, safelisted request headers included.
type corsPolicy struct {
	allowAll bool
	origins  []string
}

func newCORSPolicy(origins []string) corsPolicy {
	return corsPolicy{allowAll: slices.Contains(origins, "*"), origins: origins}
}

func (c corsPolicy) allows(origin string) bool {
	return c.allowAll || slices.Contains(c.origins, origin)
}

func (s *Server) corsHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := r.Header["Origin"]; !ok {
			next.ServeHTTP(w, r)
			return
		}
		origin := r.Header.Get("Origin")
		if _, ok := r.Header["Access-Control-Request-Method"]; ok && r.Method == http.MethodOptions {
			s.cors.preflight(w, r, origin)
			return
		}
		h := w.Header()
		if s.cors.allowAll {
			h.Set("Access-Control-Allow-Origin", "*")
		} else if s.cors.allows(origin) {
			h.Set("Access-Control-Allow-Origin", origin)
			h.Add("Vary", "Origin")
		}
		h.Set("Access-Control-Expose-Headers", corsExposeHeaders)
		next.ServeHTTP(w, r)
	})
}

func (c corsPolicy) preflight(w http.ResponseWriter, r *http.Request, origin string) {
	h := w.Header()
	if c.allowAll {
		h.Set("Access-Control-Allow-Origin", "*")
	} else {
		h.Set("Vary", "Origin")
	}
	h.Set("Access-Control-Allow-Methods", corsAllowMethods)
	h.Set("Access-Control-Max-Age", corsMaxAge)
	h.Set("Access-Control-Allow-Headers", corsAllowHeaders)

	var failures []string
	if c.allows(origin) {
		if !c.allowAll {
			h.Set("Access-Control-Allow-Origin", origin)
		}
	} else {
		failures = append(failures, "origin")
	}
	if m := r.Header.Get("Access-Control-Request-Method"); m != http.MethodGet && m != http.MethodPost {
		failures = append(failures, "method")
	}
	if requested, ok := r.Header["Access-Control-Request-Headers"]; ok {
		for name := range strings.SplitSeq(strings.ToLower(requested[0]), ",") {
			if !slices.Contains(corsRequestHeaders, strings.TrimSpace(name)) {
				failures = append(failures, "headers")
				break
			}
		}
	}
	if _, ok := r.Header["Access-Control-Request-Private-Network"]; ok {
		failures = append(failures, "private-network")
	}

	h.Set("Content-Type", "text/plain; charset=utf-8")
	if len(failures) > 0 {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, "Disallowed CORS "+strings.Join(failures, ", "))
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, "OK")
}

func (s *Server) enforceRateLimit(w http.ResponseWriter, r *http.Request) error {
	identifier := "ip:" + clientIP(r)
	authenticated := false
	var override *int
	if presented := r.Header.Get("X-API-Key"); presented != "" {
		key, err := s.Keys.Verify(r.Context(), presented)
		if err != nil {
			return err
		}
		if key == nil {
			return apperr.New("invalid_api_key", http.StatusUnauthorized, "API key not valid")
		}
		identifier = "key:" + key.ID
		authenticated = true
		if key.RateLimitOverride != nil {
			override = new(int(*key.RateLimitOverride))
		}
	}

	d, err := s.Limiter.Check(r.Context(), identifier, authenticated, override)
	if err != nil {
		return err
	}
	limit, remaining := strconv.Itoa(d.Limit), strconv.Itoa(d.Remaining)
	w.Header().Set("X-RateLimit-Limit", limit)
	w.Header().Set("X-RateLimit-Remaining", remaining)
	if !d.Allowed {
		return &apperr.Error{
			Code:    "rate_limited",
			Status:  http.StatusTooManyRequests,
			Message: "rate limit exceeded",
			Headers: map[string]string{
				"X-RateLimit-Limit":     limit,
				"X-RateLimit-Remaining": remaining,
				"Retry-After":           strconv.Itoa(d.RetryAfter),
			},
		}
	}
	return nil
}
