package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/paul-wtf/linkhop/backend-go/internal/db"
	"github.com/paul-wtf/linkhop/backend-go/internal/models"
)

func echoRoute(env *testEnv, opts ...routeOpt) {
	env.srv.handle("GET /echo", func(w http.ResponseWriter, r *http.Request) error {
		return writeJSON(w, http.StatusOK, map[string]string{"ip": clientIP(r), "origin": requestOrigin(r)})
	}, opts...)
}

func echoRequest(t *testing.T, env *testEnv, peer string, header ...string) map[string]string {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/echo", nil)
	req.RemoteAddr = peer
	req.Host = "linkhop.example"
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	rec := env.do(req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body)
	}
	return decodeBody[map[string]string](t, rec)
}

func withForwardedAllowIPs(ips ...string) func(*Deps) {
	return func(d *Deps) { d.Settings.ForwardedAllowIPs = ips }
}

func TestClientIPTrustsOnlyConfiguredProxies(t *testing.T) {
	tests := []struct {
		name  string
		allow []string
		peer  string
		xff   string
		want  string
	}{
		{"untrusted peer", []string{"127.0.0.1"}, "10.0.0.5:4711", "1.2.3.4", "10.0.0.5"},
		{"trusted network", []string{"10.0.0.0/8"}, "10.0.0.5:4711", "1.2.3.4", "1.2.3.4"},
		{"rightmost untrusted", []string{"10.0.0.0/8"}, "10.0.0.5:4711", "6.6.6.6, 1.2.3.4", "1.2.3.4"},
		{"skips trusted hops", []string{"10.0.0.0/8"}, "10.0.0.5:4711", "6.6.6.6, 1.2.3.4, 10.1.1.1", "1.2.3.4"},
		{"all hops trusted", []string{"10.0.0.0/8"}, "10.0.0.5:4711", "10.2.2.2, 10.1.1.1", "10.2.2.2"},
		{"star trusts any peer", []string{"*"}, "203.0.113.9:4711", "1.2.3.4", "1.2.3.4"},
		{"single address", []string{"127.0.0.1"}, "127.0.0.1:4711", "1.2.3.4", "1.2.3.4"},
		{"ipv6 peer", []string{"::1"}, "[::1]:4711", "2001:db8::7", "2001:db8::7"},
		{"no header", []string{"10.0.0.0/8"}, "10.0.0.5:4711", "", "10.0.0.5"},
		{"empty header", []string{"10.0.0.0/8"}, "10.0.0.5:4711", " ", "10.0.0.5"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestServer(t, withForwardedAllowIPs(tc.allow...))
			echoRoute(env)
			var header []string
			if tc.xff != "" {
				header = []string{"X-Forwarded-For", tc.xff}
			}
			if got := echoRequest(t, env, tc.peer, header...)["ip"]; got != tc.want {
				t.Errorf("clientIP = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestClientIPJoinsRepeatedForwardedForHeaders(t *testing.T) {
	env := newTestServer(t, withForwardedAllowIPs("10.0.0.0/8"))
	echoRoute(env)
	req := httptest.NewRequest(http.MethodGet, "/echo", nil)
	req.RemoteAddr = "10.0.0.5:4711"
	req.Header.Add("X-Forwarded-For", "1.2.3.4")
	req.Header.Add("X-Forwarded-For", "5.6.7.8")
	if got := decodeBody[map[string]string](t, env.do(req))["ip"]; got != "5.6.7.8" {
		t.Errorf("clientIP = %q, want the rightmost untrusted address", got)
	}
}

func TestRequestOriginUsesForwardedProto(t *testing.T) {
	env := newTestServer(t, withForwardedAllowIPs("10.0.0.0/8"))
	echoRoute(env)

	if got := echoRequest(t, env, "10.0.0.5:4711", "X-Forwarded-Proto", "https")["origin"]; got != "https://linkhop.example" {
		t.Errorf("trusted peer origin = %q", got)
	}
	if got := echoRequest(t, env, "192.0.2.1:4711", "X-Forwarded-Proto", "https")["origin"]; got != "http://linkhop.example" {
		t.Errorf("untrusted peer origin = %q", got)
	}
	if got := echoRequest(t, env, "10.0.0.5:4711", "X-Forwarded-Proto", "gopher")["origin"]; got != "http://linkhop.example" {
		t.Errorf("unknown proto origin = %q", got)
	}
	if got := echoRequest(t, env, "10.0.0.5:4711")["origin"]; got != "http://linkhop.example" {
		t.Errorf("no header origin = %q", got)
	}

	for _, tc := range []struct {
		lines []string
		want  string
	}{
		{[]string{"http", "https"}, "https://linkhop.example"},
		{[]string{"https", "http"}, "http://linkhop.example"},
	} {
		req := httptest.NewRequest(http.MethodGet, "/echo", nil)
		req.RemoteAddr = "10.0.0.5:4711"
		req.Host = "linkhop.example"
		for _, v := range tc.lines {
			req.Header.Add("X-Forwarded-Proto", v)
		}
		if got := decodeBody[map[string]string](t, env.do(req))["origin"]; got != tc.want {
			t.Errorf("X-Forwarded-Proto lines %v: origin = %q, want the last line's %q", tc.lines, got, tc.want)
		}
	}

	req := httptest.NewRequest(http.MethodGet, "https://linkhop.example/echo", nil)
	if got := decodeBody[map[string]string](t, env.do(req))["origin"]; got != "https://linkhop.example" {
		t.Errorf("TLS origin = %q", got)
	}
}

func withRateLimits(anonymous, withKey int) func(*Deps) {
	return func(d *Deps) {
		d.Settings.RateAnonymousPerMinute = anonymous
		d.Settings.RateWithKeyPerMinute = withKey
	}
}

func limitedRoute(env *testEnv) {
	env.srv.handle("GET /limited", func(w http.ResponseWriter, r *http.Request) error {
		return writeJSON(w, http.StatusOK, map[string]string{"ok": "yes"})
	}, withRateLimit())
}

func TestRateLimitHeadersAndRetryAfter(t *testing.T) {
	env := newTestServer(t, withRateLimits(2, 10))
	limitedRoute(env)

	r1 := env.get("/limited")
	if r1.Code != 200 || r1.Header().Get("X-RateLimit-Limit") != "2" || r1.Header().Get("X-RateLimit-Remaining") != "1" {
		t.Fatalf("first: %d %v", r1.Code, r1.Header())
	}
	r2 := env.get("/limited")
	if r2.Code != 200 || r2.Header().Get("X-RateLimit-Remaining") != "0" {
		t.Fatalf("second: %d %v", r2.Code, r2.Header())
	}
	r3 := env.get("/limited")
	if r3.Code != 429 {
		t.Fatalf("third: status %d", r3.Code)
	}
	if got := decodeBody[models.ErrorResponse](t, r3).Error; got != (models.ErrorBody{Code: "rate_limited", Message: "rate limit exceeded"}) {
		t.Errorf("body = %+v", got)
	}
	if r3.Header().Get("X-RateLimit-Limit") != "2" || r3.Header().Get("X-RateLimit-Remaining") != "0" {
		t.Errorf("429 headers = %v", r3.Header())
	}
	if n, err := strconv.Atoi(r3.Header().Get("Retry-After")); err != nil || n < 1 || n > 60 {
		t.Errorf("Retry-After = %q", r3.Header().Get("Retry-After"))
	}

	if rec := env.get("/api/v1/services"); rec.Header().Get("X-RateLimit-Limit") != "" {
		t.Errorf("unlimited route carries rate-limit headers: %v", rec.Header())
	}
}

func TestRateLimitHeadersOnStreams(t *testing.T) {
	env := newTestServer(t, withRateLimits(5, 10))
	env.srv.handle("GET /stream", func(w http.ResponseWriter, _ *http.Request) error {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "event: source\n\n")
		return http.NewResponseController(w).Flush()
	}, withRateLimit())

	rec := env.get("/stream")
	if !rec.Flushed || rec.Header().Get("X-RateLimit-Limit") != "5" || rec.Header().Get("X-RateLimit-Remaining") != "4" {
		t.Errorf("flushed = %v, headers = %v", rec.Flushed, rec.Header())
	}
}

func TestRateLimitValidKeyUsesHigherLimitAndOverride(t *testing.T) {
	env := newTestServer(t, withRateLimits(2, 10))
	limitedRoute(env)
	env.keys.keys["lhk_valid"] = &db.APIKey{ID: "k1"}
	env.keys.keys["lhk_override"] = &db.APIKey{ID: "k2", RateLimitOverride: new(int32(3))}

	for i := range 5 {
		rec := env.get("/limited", "X-API-Key", "lhk_valid")
		if rec.Code != 200 || rec.Header().Get("X-RateLimit-Limit") != "10" {
			t.Fatalf("request %d: %d %v", i, rec.Code, rec.Header())
		}
	}
	if got := env.get("/limited", "X-API-Key", "lhk_override").Header().Get("X-RateLimit-Limit"); got != "3" {
		t.Errorf("override limit = %q", got)
	}
	if !env.mr.Exists(rateKey(t, env, "key:k1")) {
		t.Errorf("no window for key:k1; keys %v", env.mr.Keys())
	}
	if got := env.get("/limited").Header().Get("X-RateLimit-Remaining"); got != "1" {
		t.Errorf("anonymous budget touched by keyed requests: remaining %q", got)
	}
}

func TestRateLimitInvalidKeyIs401(t *testing.T) {
	env := newTestServer(t)
	limitedRoute(env)
	rec := env.get("/limited", "X-API-Key", "lhk_this_is_garbage_and_does_not_exist")
	if rec.Code != 401 {
		t.Fatalf("status = %d", rec.Code)
	}
	if got := decodeBody[models.ErrorResponse](t, rec).Error; got != (models.ErrorBody{Code: "invalid_api_key", Message: "API key not valid"}) {
		t.Errorf("body = %+v", got)
	}
	if len(env.mr.Keys()) != 0 {
		t.Errorf("invalid key consumed a budget: %v", env.mr.Keys())
	}
}

func TestRateLimitEmptyKeyIsAnonymous(t *testing.T) {
	env := newTestServer(t)
	limitedRoute(env)
	req := httptest.NewRequest(http.MethodGet, "/limited", nil)
	req.Header["X-Api-Key"] = []string{""}
	if rec := env.do(req); rec.Code != 200 || env.keys.calls != 0 {
		t.Errorf("status = %d, verify calls = %d", rec.Code, env.keys.calls)
	}
}

func TestRateLimitVerifyFailureIsServerError(t *testing.T) {
	for _, err := range []error{errors.New("connection refused"), context.Canceled} {
		env := newTestServer(t)
		limitedRoute(env)
		env.keys.err = err
		rec := env.get("/limited", "X-API-Key", "lhk_anything")
		if rec.Code != 500 {
			t.Errorf("%v: status = %d, want 500", err, rec.Code)
		}
		if got := decodeBody[models.ErrorResponse](t, rec).Error.Code; got != "server_error" {
			t.Errorf("%v: code = %q", err, got)
		}
	}
}

func TestRateLimitRedisFailureIsServerError(t *testing.T) {
	env := newTestServer(t)
	limitedRoute(env)
	env.mr.Close()
	if rec := env.get("/limited"); rec.Code != 500 {
		t.Errorf("status = %d, want 500", rec.Code)
	}
}

func TestRateLimitKeysOnForwardedClient(t *testing.T) {
	env := newTestServer(t, withRateLimits(1, 10), withForwardedAllowIPs("10.0.0.0/8"))
	limitedRoute(env)

	request := func(client string) int {
		req := httptest.NewRequest(http.MethodGet, "/limited", nil)
		req.RemoteAddr = "10.0.0.5:4711"
		req.Header.Set("X-Forwarded-For", client)
		return env.do(req).Code
	}
	if got := request("1.2.3.4"); got != 200 {
		t.Fatalf("first client: %d", got)
	}
	if got := request("5.6.7.8"); got != 200 {
		t.Errorf("second client shares the first one's budget: %d", got)
	}
	if got := request("1.2.3.4"); got != 429 {
		t.Errorf("first client again: %d, want 429", got)
	}
	if !env.mr.Exists(rateKey(t, env, "ip:1.2.3.4")) || !env.mr.Exists(rateKey(t, env, "ip:5.6.7.8")) {
		t.Errorf("keys = %v", env.mr.Keys())
	}
}

func rateKey(t *testing.T, env *testEnv, identifier string) string {
	t.Helper()
	for _, k := range env.mr.Keys() {
		if strings.HasPrefix(k, "rl:"+identifier+":") {
			return k
		}
	}
	return "rl:" + identifier + ":<missing>"
}

func withCORS(origins ...string) func(*Deps) {
	return func(d *Deps) { d.Settings.CORSAllowOrigins = origins }
}

func TestCORSStarletteBehaviour(t *testing.T) {
	const expose = "X-RateLimit-Limit, X-RateLimit-Remaining, Retry-After"
	request := func(t *testing.T, origins []string, method string, header ...string) *httptest.ResponseRecorder {
		t.Helper()
		env := newTestServer(t, withCORS(origins...))
		req := httptest.NewRequest(method, "/api/v1/services", nil)
		for i := 0; i+1 < len(header); i += 2 {
			req.Header.Set(header[i], header[i+1])
		}
		return env.do(req)
	}

	t.Run("any origin by default", func(t *testing.T) {
		rec := request(t, []string{"*"}, http.MethodGet, "Origin", "https://paul.wtf")
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "*" {
			t.Errorf("Allow-Origin = %q", got)
		}
		if got := rec.Header().Get("Access-Control-Expose-Headers"); got != expose {
			t.Errorf("Expose-Headers = %q", got)
		}
		if got := rec.Header().Values("Vary"); len(got) != 0 {
			t.Errorf("Vary = %v", got)
		}
	})
	t.Run("listed origin is echoed", func(t *testing.T) {
		rec := request(t, []string{"https://linkhop.example", "https://paul.wtf"}, http.MethodGet, "Origin", "https://paul.wtf")
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "https://paul.wtf" {
			t.Errorf("Allow-Origin = %q", got)
		}
		if got := rec.Header().Get("Vary"); got != "Origin" {
			t.Errorf("Vary = %q", got)
		}
		if got := rec.Header().Get("Access-Control-Expose-Headers"); got != expose {
			t.Errorf("Expose-Headers = %q", got)
		}
	})
	t.Run("unlisted origin gets no allow header", func(t *testing.T) {
		rec := request(t, []string{"https://linkhop.example"}, http.MethodGet, "Origin", "https://evil.example")
		if rec.Code != 200 {
			t.Errorf("status = %d", rec.Code)
		}
		if _, ok := rec.Header()["Access-Control-Allow-Origin"]; ok {
			t.Errorf("Allow-Origin set: %v", rec.Header())
		}
	})
	t.Run("no origin, no CORS headers", func(t *testing.T) {
		rec := request(t, []string{"*"}, http.MethodGet)
		for name := range rec.Header() {
			if strings.HasPrefix(name, "Access-Control-") {
				t.Errorf("%s set without Origin", name)
			}
		}
	})
	t.Run("preflight allows GET and POST", func(t *testing.T) {
		rec := request(t, []string{"https://paul.wtf"}, http.MethodOptions,
			"Origin", "https://paul.wtf", "Access-Control-Request-Method", "GET",
			"Access-Control-Request-Headers", "x-api-key, content-type")
		if rec.Code != 200 || rec.Body.String() != "OK" {
			t.Fatalf("status = %d, body = %q", rec.Code, rec.Body)
		}
		want := map[string]string{
			"Access-Control-Allow-Origin":  "https://paul.wtf",
			"Access-Control-Allow-Methods": "GET, POST",
			"Access-Control-Allow-Headers": "Accept, Accept-Language, Content-Language, Content-Type, X-API-Key",
			"Access-Control-Max-Age":       "600",
			"Vary":                         "Origin",
			"Content-Type":                 "text/plain; charset=utf-8",
		}
		for name, value := range want {
			if got := rec.Header().Get(name); got != value {
				t.Errorf("%s = %q, want %q", name, got, value)
			}
		}
		if _, ok := rec.Header()["Access-Control-Expose-Headers"]; ok {
			t.Errorf("preflight exposes headers")
		}
	})
	t.Run("preflight with any origin", func(t *testing.T) {
		rec := request(t, []string{"*"}, http.MethodOptions, "Origin", "https://paul.wtf", "Access-Control-Request-Method", "POST")
		if rec.Code != 200 || rec.Header().Get("Access-Control-Allow-Origin") != "*" || rec.Header().Get("Vary") != "" {
			t.Errorf("status = %d, headers = %v", rec.Code, rec.Header())
		}
	})
	t.Run("preflight failures", func(t *testing.T) {
		tests := []struct {
			origins []string
			header  []string
			body    string
		}{
			{[]string{"https://paul.wtf"}, []string{"Origin", "https://evil.example", "Access-Control-Request-Method", "GET"}, "Disallowed CORS origin"},
			{[]string{"*"}, []string{"Origin", "https://paul.wtf", "Access-Control-Request-Method", "DELETE"}, "Disallowed CORS method"},
			{[]string{"*"}, []string{"Origin", "https://paul.wtf", "Access-Control-Request-Method", "GET", "Access-Control-Request-Headers", "X-API-Key, Authorization"}, "Disallowed CORS headers"},
			{[]string{"https://paul.wtf"}, []string{"Origin", "https://evil.example", "Access-Control-Request-Method", "PUT"}, "Disallowed CORS origin, method"},
		}
		for _, tc := range tests {
			rec := request(t, tc.origins, http.MethodOptions, tc.header...)
			if rec.Code != 400 || rec.Body.String() != tc.body {
				t.Errorf("%v: status = %d, body = %q, want %q", tc.header, rec.Code, rec.Body, tc.body)
			}
		}
	})
	t.Run("OPTIONS without request method is not a preflight", func(t *testing.T) {
		rec := request(t, []string{"*"}, http.MethodOptions, "Origin", "https://paul.wtf")
		if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Access-Control-Allow-Origin") != "*" {
			t.Errorf("status = %d, headers = %v", rec.Code, rec.Header())
		}
	})
	t.Run("error responses carry CORS headers", func(t *testing.T) {
		env := newTestServer(t, withCORS("https://paul.wtf"), withRateLimits(0, 10))
		limitedRoute(env)
		rec := env.get("/limited", "Origin", "https://paul.wtf")
		if rec.Code != 429 || rec.Header().Get("Access-Control-Allow-Origin") != "https://paul.wtf" {
			t.Errorf("status = %d, headers = %v", rec.Code, rec.Header())
		}
	})
}

func TestRequestIDAndAccessLog(t *testing.T) {
	env := newTestServer(t)
	env.srv.handle("GET /logged", func(w http.ResponseWriter, r *http.Request) error {
		env.srv.Logger.InfoContext(r.Context(), "inside handler")
		w.WriteHeader(http.StatusTeapot)
		return nil
	})

	env.get("/logged?secret=1", "X-Request-ID", "abc-123")
	logs := env.logs.String()
	if !regexp.MustCompile(`"msg":"inside handler".*"request_id":"abc-123"`).MatchString(logs) {
		t.Errorf("handler log lacks the incoming request id:\n%s", logs)
	}
	access := regexp.MustCompile(`\{[^\n]*"msg":"request"[^\n]*\}`).FindString(logs)
	for _, want := range []string{`"method":"GET"`, `"path":"/logged"`, `"status":418`, `"duration_ms":`, `"request_id":"abc-123"`} {
		if !strings.Contains(access, want) {
			t.Errorf("access log %q lacks %s", access, want)
		}
	}

	env.get("/logged")
	ids := regexp.MustCompile(`"msg":"inside handler"[^\n]*"request_id":"([^"]*)"`).FindAllStringSubmatch(env.logs.String(), -1)
	if len(ids) != 2 || !regexp.MustCompile(`^[0-9a-f]{16}$`).MatchString(ids[1][1]) {
		t.Errorf("generated request id = %v, want 16 hex characters", ids)
	}

	env.get("/logged", "X-Request-ID", strings.Repeat("x", 500))
	if strings.Contains(env.logs.String(), strings.Repeat("x", 500)) {
		t.Errorf("an oversized request id reached the log")
	}
}

func TestAccessLogDefaultsToStatus200(t *testing.T) {
	env := newTestServer(t)
	env.srv.handle("GET /silent", func(w http.ResponseWriter, r *http.Request) error {
		_, err := io.WriteString(w, "hi")
		return err
	})
	env.get("/silent")
	if !strings.Contains(env.logs.String(), `"status":200`) {
		t.Errorf("logs:\n%s", env.logs)
	}
}
