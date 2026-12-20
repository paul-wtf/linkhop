package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

type result struct {
	code           int
	stdout, stderr string
}

func runCLI(env []string, args ...string) result {
	var stdout, stderr bytes.Buffer
	code := run(args, &stdout, &stderr, env)
	return result{code: code, stdout: stdout.String(), stderr: stderr.String()}
}

func testDatabaseEnv(t *testing.T) []string {
	t.Helper()
	base := os.Getenv("LINKHOP_TEST_DATABASE_URL")
	if base == "" {
		t.Skip("LINKHOP_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	schema := "test_cli_" + strings.ToLower(rand.Text()[:12])

	admin, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer admin.Close(ctx)
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatalf("create schema: %v", err)
	}
	t.Cleanup(func() {
		conn, err := pgx.Connect(context.Background(), base)
		if err != nil {
			t.Errorf("cleanup connect: %v", err)
			return
		}
		defer conn.Close(context.Background())
		if _, err := conn.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Errorf("drop schema: %v", err)
		}
	})

	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	return []string{"LINKHOP_DATABASE_URL=" + u.String()}
}

func storedOverride(t *testing.T, env []string, id string) *int32 {
	t.Helper()
	dsn, _ := strings.CutPrefix(env[0], "LINKHOP_DATABASE_URL=")
	conn, err := pgx.Connect(context.Background(), dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer conn.Close(context.Background())
	var override *int32
	if err := conn.QueryRow(context.Background(), "SELECT rate_limit_override FROM api_keys WHERE id = $1", id).Scan(&override); err != nil {
		t.Fatalf("read override: %v", err)
	}
	return override
}

var createdLine = regexp.MustCompile(`^key id=(\S+) prefix=(\S+)\nplaintext \(one-time\): (lhk_\S+)\n$`)

func TestKeyLifecycle(t *testing.T) {
	env := testDatabaseEnv(t)

	for range 2 {
		if r := runCLI(env, "migrate"); r.code != 0 {
			t.Fatalf("migrate: exit %d, stderr %q", r.code, r.stderr)
		}
	}

	r := runCLI(env, "key", "create", "--note", "test", "--override", "5")
	if r.code != 0 {
		t.Fatalf("key create: exit %d, stderr %q", r.code, r.stderr)
	}
	m := createdLine.FindStringSubmatch(r.stdout)
	if m == nil {
		t.Fatalf("key create output %q", r.stdout)
	}
	id, prefix, plain := m[1], m[2], m[3]
	if !strings.HasPrefix(plain, prefix) {
		t.Errorf("plaintext %q does not start with prefix %q", plain, prefix)
	}
	if got := storedOverride(t, env, id); got == nil || *got != 5 {
		t.Errorf("rate_limit_override = %v, want 5", got)
	}

	r = runCLI(env, "key", "list")
	if want := fmt.Sprintf("id=%s prefix=%s note='test' [active]\n", id, prefix); r.code != 0 || r.stdout != want {
		t.Fatalf("key list: exit %d, stdout %q, want %q", r.code, r.stdout, want)
	}

	r = runCLI(env, "key", "revoke", id)
	if r.code != 0 || r.stdout != "revoked: "+id+"\n" {
		t.Fatalf("key revoke: exit %d, stdout %q, stderr %q", r.code, r.stdout, r.stderr)
	}

	r = runCLI(env, "key", "list")
	revoked := regexp.MustCompile(`^id=` + regexp.QuoteMeta(id) + ` prefix=` + regexp.QuoteMeta(prefix) +
		` note='test' \[revoked at \d{4}-\d\d-\d\d \d\d:\d\d:\d\d(\.\d{6})?\+00:00\]\n$`)
	if r.code != 0 || !revoked.MatchString(r.stdout) {
		t.Fatalf("key list after revoke: exit %d, stdout %q", r.code, r.stdout)
	}

	// The UPDATE matches revoked rows too, as in cli.py.
	if r := runCLI(env, "key", "revoke", id); r.code != 0 || r.stdout != "revoked: "+id+"\n" {
		t.Fatalf("second revoke: exit %d, stdout %q, stderr %q", r.code, r.stdout, r.stderr)
	}

	missing := "00000000-0000-4000-8000-000000000000"
	r = runCLI(env, "key", "revoke", missing)
	if r.code != 1 || r.stderr != "no such key: "+missing+"\n" || r.stdout != "" {
		t.Fatalf("revoke unknown: exit %d, stdout %q, stderr %q", r.code, r.stdout, r.stderr)
	}
}

func TestKeyListNoteWithoutNote(t *testing.T) {
	env := testDatabaseEnv(t)
	if r := runCLI(env, "migrate"); r.code != 0 {
		t.Fatalf("migrate: exit %d, stderr %q", r.code, r.stderr)
	}
	if r := runCLI(env, "key", "create"); r.code != 0 {
		t.Fatalf("key create: exit %d, stderr %q", r.code, r.stderr)
	}
	r := runCLI(env, "key", "list")
	if r.code != 0 || !strings.HasSuffix(r.stdout, " note=None [active]\n") {
		t.Fatalf("key list: exit %d, stdout %q", r.code, r.stdout)
	}
}

func TestUsageErrors(t *testing.T) {
	cases := [][]string{
		{"nope"},
		{"key"},
		{"key", "create", "--override", "0"},
		{"key", "create", "--override", "x"},
		{"key", "revoke"},
		{"key", "revoke", "a", "b"},
		{"discord", "register"},
		{"discord", "unregister", "--app-id", "1", "--token", "t"},
		{"serve", "extra"},
	}
	for _, args := range cases {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			r := runCLI(nil, args...)
			if r.code != 2 || r.stderr == "" {
				t.Errorf("exit %d, stderr %q; want exit 2 with a message", r.code, r.stderr)
			}
		})
	}
}

func TestPyRepr(t *testing.T) {
	cases := map[string]string{
		"test":       `'test'`,
		"":           `''`,
		"it's":       `"it's"`,
		`it's "x"`:   `'it\'s "x"'`,
		"a\\b":       `'a\\b'`,
		"tab\tnl\n":  `'tab\tnl\n'`,
		"\x00\x7f":   `'\x00\x7f'`,
		"grüß 🎵":     `'grüß 🎵'`,
		"nb\u00a0sp": `'nb\xa0sp'`,
		"zw\u200bsp": `'zw\u200bsp'`,
		"\u00ad":     `'\xad'`,
		"\U000e0001": `'\U000e0001'`,
	}
	for in, want := range cases {
		if got := pyRepr(in); got != want {
			t.Errorf("pyRepr(%q) = %s, want %s", in, got, want)
		}
	}
}

func TestPyTime(t *testing.T) {
	berlin := time.FixedZone("CET", 3600)
	cases := []struct {
		in   time.Time
		want string
	}{
		{time.Date(2026, 12, 20, 11, 4, 5, 123456789, berlin), "2026-12-20 10:04:05.123456+00:00"},
		{time.Date(2026, 12, 20, 10, 4, 5, 0, time.UTC), "2026-12-20 10:04:05+00:00"},
		{time.Date(2026, 12, 20, 10, 4, 5, 999, time.UTC), "2026-12-20 10:04:05+00:00"},
	}
	for _, tc := range cases {
		if got := pyTime(tc.in); got != tc.want {
			t.Errorf("pyTime(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestOpenAPIToFile(t *testing.T) {
	out := filepath.Join(t.TempDir(), "openapi.json")
	if r := runCLI(nil, "openapi", "-o", out); r.code != 0 || r.stdout != "" {
		t.Fatalf("exit %d, stdout %q, stderr %q", r.code, r.stdout, r.stderr)
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		OpenAPI string `json:"openapi"`
		Info    struct {
			Title   string `json:"title"`
			Version string `json:"version"`
		} `json:"info"`
		Paths map[string]any `json:"paths"`
	}
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	if spec.Info.Title != "linkhop" || spec.Info.Version != version() || spec.Paths["/api/v1/convert"] == nil {
		t.Errorf("unexpected spec header: %+v", spec.Info)
	}
}

func TestOpenAPIToStdout(t *testing.T) {
	r := runCLI(nil, "openapi")
	if r.code != 0 || !json.Valid([]byte(r.stdout)) {
		t.Fatalf("exit %d, stdout starts %.60q", r.code, r.stdout)
	}
}

func TestVersionFallback(t *testing.T) {
	if got := version(); got != "0.0.0" {
		t.Errorf("version() under go test = %q, want 0.0.0", got)
	}
	buildVersion = "9.9.9"
	t.Cleanup(func() { buildVersion = "" })
	if got := version(); got != "9.9.9" {
		t.Errorf("version() with buildVersion set = %q, want 9.9.9", got)
	}
	for in, want := range map[string]string{"": "0.0.0", "(devel)": "0.0.0", "v0.4.0": "0.4.0"} {
		if got := moduleVersion(in); got != want {
			t.Errorf("moduleVersion(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestHealthcheck(t *testing.T) {
	for status, want := range map[int]int{http.StatusOK: 0, http.StatusServiceUnavailable: 1} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/v1/health" {
				http.NotFound(w, r)
				return
			}
			w.WriteHeader(status)
		}))
		_, port, err := net.SplitHostPort(srv.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		for _, addr := range []string{":" + port, "0.0.0.0:" + port, "127.0.0.1:" + port} {
			if r := runCLI([]string{"LINKHOP_ADDR=" + addr}, "healthcheck"); r.code != want {
				t.Errorf("health %d at %s: exit %d, want %d (stderr %q)", status, addr, r.code, want, r.stderr)
			}
		}
		srv.Close()
	}

	if r := runCLI([]string{"LINKHOP_ADDR=127.0.0.1:1"}, "healthcheck"); r.code != 1 {
		t.Errorf("unreachable: exit %d, want 1", r.code)
	}
	if r := runCLI([]string{"LINKHOP_ADDR=no-port"}, "healthcheck"); r.code != 1 || r.stderr == "" {
		t.Errorf("bad addr: exit %d, stderr %q; want exit 1 with a message", r.code, r.stderr)
	}
}

func TestHealthURL(t *testing.T) {
	cases := map[string]string{
		":8080":          "http://127.0.0.1:8080/api/v1/health",
		":9000":          "http://127.0.0.1:9000/api/v1/health",
		"0.0.0.0:9001":   "http://127.0.0.1:9001/api/v1/health",
		"[::]:9002":      "http://127.0.0.1:9002/api/v1/health",
		"localhost:7000": "http://localhost:7000/api/v1/health",
		"10.1.2.3:80":    "http://10.1.2.3:80/api/v1/health",
		"[::1]:8080":     "http://[::1]:8080/api/v1/health",
	}
	for addr, want := range cases {
		got, err := healthURL(addr)
		if err != nil || got != want {
			t.Errorf("healthURL(%q) = %q, %v; want %q", addr, got, err, want)
		}
	}
	if _, err := healthURL("8080"); err == nil {
		t.Error("healthURL(\"8080\") succeeded, want an error")
	}
}

type discordCall struct {
	path, auth string
	body       []any
}

func fakeDiscord(t *testing.T, status int) *[]discordCall {
	t.Helper()
	var calls []discordCall
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body []any
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Errorf("body %q: %v", raw, err)
		}
		calls = append(calls, discordCall{path: r.Method + " " + r.URL.Path, auth: r.Header.Get("Authorization"), body: body})
		w.WriteHeader(status)
		if status >= 400 {
			_, _ = io.WriteString(w, `{"message":"401: Unauthorized"}`)
		}
	}))
	t.Cleanup(srv.Close)
	discordAPI = srv.URL
	t.Cleanup(func() { discordAPI = "" })
	return &calls
}

func TestDiscordRegister(t *testing.T) {
	calls := fakeDiscord(t, http.StatusOK)

	r := runCLI([]string{"DISCORD_BOT_TOKEN=envtoken"}, "discord", "register", "--app-id", "42")
	if r.code != 0 || r.stdout != "registered 2 commands\n" {
		t.Fatalf("exit %d, stdout %q, stderr %q", r.code, r.stdout, r.stderr)
	}
	r = runCLI([]string{"DISCORD_BOT_TOKEN=envtoken"}, "discord", "register", "--app-id", "42", "--token", "flagtoken", "--guild-id", "7")
	if r.code != 0 {
		t.Fatalf("guild register: exit %d, stderr %q", r.code, r.stderr)
	}

	want := []discordCall{
		{path: "PUT /applications/42/commands", auth: "Bot envtoken"},
		{path: "PUT /applications/42/guilds/7/commands", auth: "Bot flagtoken"},
	}
	if len(*calls) != len(want) {
		t.Fatalf("calls = %+v", *calls)
	}
	for i, c := range *calls {
		if c.path != want[i].path || c.auth != want[i].auth || len(c.body) != 2 {
			t.Errorf("call %d = %s %s with %d commands, want %s %s with 2", i, c.path, c.auth, len(c.body), want[i].path, want[i].auth)
		}
	}
}

func TestDiscordUnregister(t *testing.T) {
	calls := fakeDiscord(t, http.StatusOK)

	r := runCLI(nil, "discord", "unregister", "--app-id", "42", "--token", "t", "--guild-id", "7")
	if r.code != 0 || r.stdout != "removed the commands registered for server 7\n" {
		t.Fatalf("exit %d, stdout %q, stderr %q", r.code, r.stdout, r.stderr)
	}
	if len(*calls) != 1 || (*calls)[0].path != "PUT /applications/42/guilds/7/commands" || (*calls)[0].body == nil || len((*calls)[0].body) != 0 {
		t.Fatalf("calls = %+v, want one PUT with []", *calls)
	}
}

func TestDiscordRefused(t *testing.T) {
	fakeDiscord(t, http.StatusUnauthorized)

	r := runCLI(nil, "discord", "register", "--app-id", "42", "--token", "bad")
	if r.code != 1 || r.stderr != "discord refused: 401 {\"message\":\"401: Unauthorized\"}\n" || r.stdout != "" {
		t.Fatalf("exit %d, stdout %q, stderr %q", r.code, r.stdout, r.stderr)
	}
}

func TestDiscordTokenRequired(t *testing.T) {
	fakeDiscord(t, http.StatusOK)
	if r := runCLI([]string{"DISCORD_BOT_TOKEN="}, "discord", "register", "--app-id", "42"); r.code != 2 {
		t.Fatalf("empty token: exit %d, want 2", r.code)
	}
}
