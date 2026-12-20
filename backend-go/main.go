package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime/debug"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"github.com/paul-wtf/linkhop/backend-go/internal/apikeys"
	"github.com/paul-wtf/linkhop/backend-go/internal/app"
	"github.com/paul-wtf/linkhop/backend-go/internal/cache"
	"github.com/paul-wtf/linkhop/backend-go/internal/config"
	"github.com/paul-wtf/linkhop/backend-go/internal/db"
	"github.com/paul-wtf/linkhop/backend-go/internal/discord"
	"github.com/paul-wtf/linkhop/backend-go/internal/logging"
	"github.com/paul-wtf/linkhop/backend-go/internal/metrics"
	"github.com/paul-wtf/linkhop/backend-go/internal/ratelimit"
	"github.com/paul-wtf/linkhop/backend-go/internal/server"
)

const (
	outboundTimeout = 15 * time.Second
	shutdownTimeout = 20 * time.Second
)

var (
	buildVersion string
	discordAPI   string
)

const usageText = `usage: linkhop <command> [arguments]

commands:
  serve                       run the HTTP server (the default)
  migrate                     apply the database migrations
  key create [--note text] [--override n]
  key list
  key revoke <id>
  discord register --app-id id [--token token] [--guild-id id]
  discord unregister --app-id id [--token token] --guild-id id
  openapi [-o file]           write the OpenAPI document
  healthcheck                 exit 0 if the local server at LINKHOP_ADDR is healthy

--token defaults to $DISCORD_BOT_TOKEN.
`

var errUsage = errors.New("usage error")

func main() {
	if err := config.LoadDotEnv(".env"); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, os.Environ()))
}

type cli struct {
	stdout, stderr io.Writer
	env            []string
}

func run(args []string, stdout, stderr io.Writer, env []string) int {
	c := &cli{stdout: stdout, stderr: stderr, env: env}
	err := c.dispatch(args)
	switch {
	case err == nil, errors.Is(err, flag.ErrHelp):
		return 0
	case errors.Is(err, errUsage):
		return 2
	default:
		fmt.Fprintln(stderr, err)
		return 1
	}
}

func (c *cli) dispatch(args []string) error {
	if len(args) == 0 {
		return c.serve(nil)
	}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "serve":
		return c.serve(rest)
	case "migrate":
		return c.migrate(rest)
	case "key":
		return c.key(rest)
	case "discord":
		return c.discord(rest)
	case "openapi":
		return c.openapi(rest)
	case "healthcheck":
		return c.healthcheck(rest)
	case "help", "-h", "-help", "--help":
		fmt.Fprint(c.stdout, usageText)
		return nil
	}
	fmt.Fprintf(c.stderr, "unknown command %q\n\n%s", cmd, usageText)
	return errUsage
}

func (c *cli) flags(name string) *flag.FlagSet {
	fs := flag.NewFlagSet("linkhop "+name, flag.ContinueOnError)
	fs.SetOutput(c.stderr)
	return fs
}

func (c *cli) parse(fs *flag.FlagSet, args []string, positional int) error {
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return err
		}
		return errUsage
	}
	if fs.NArg() != positional {
		return c.usage(fs, "%s: want %d argument(s), got %d", fs.Name(), positional, fs.NArg())
	}
	return nil
}

func (c *cli) usage(fs *flag.FlagSet, format string, a ...any) error {
	fmt.Fprintf(c.stderr, format+"\n", a...)
	fs.Usage()
	return errUsage
}

func (c *cli) settings() (config.Settings, error) {
	return config.LoadFrom(c.env)
}

func (c *cli) getenv(name string) string {
	prefix := name + "="
	for _, kv := range c.env {
		if v, ok := strings.CutPrefix(kv, prefix); ok {
			return v
		}
	}
	return ""
}

func (c *cli) serve(args []string) error {
	if err := c.parse(c.flags("serve"), args, 0); err != nil {
		return err
	}
	s, err := c.settings()
	if err != nil {
		return err
	}
	logger, err := logging.New(c.stdout, s.LogLevel)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	pool, err := pgxpool.New(context.Background(), s.PgxURL())
	if err != nil {
		return fmt.Errorf("database: %w", err)
	}
	defer pool.Close()
	redisOpts, err := redis.ParseURL(s.RedisURL)
	if err != nil {
		return fmt.Errorf("redis: %w", err)
	}
	rdb := redis.NewClient(redisOpts)
	defer rdb.Close()

	client := &http.Client{Timeout: outboundTimeout}
	queries := db.New(pool)
	ver := version()
	srv := server.New(server.Deps{
		Settings: s,
		Adapters: app.BuildRegistry(s, client, logger),
		Cache:    cache.New(rdb, s.CacheTTL),
		Limiter:  ratelimit.New(rdb, s.RateAnonymousPerMinute, s.RateWithKeyPerMinute),
		Keys:     apikeys.New(queries),
		Shares:   queries,
		PingDB:   pool.Ping,
		HTTP:     client,
		Metrics:  metrics.New(),
		Logger:   logger,
		Version:  ver,
	})

	ln, err := net.Listen("tcp", s.Addr)
	if err != nil {
		return err
	}
	hs := &http.Server{
		Handler:           srv,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
	}
	served := make(chan error, 1)
	go func() { served <- hs.Serve(ln) }()
	logger.Info("linkhop listening", "addr", ln.Addr().String(), "version", ver)

	select {
	case err := <-served:
		return err
	case <-ctx.Done():
	}
	// A second signal now ends the process at once, as it does under uvicorn.
	stop()
	logger.Info("shutting down", "timeout", shutdownTimeout.String())

	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := hs.Shutdown(shutdownCtx); err != nil {
		logger.Warn("requests still running at the shutdown deadline, closing their connections", "error", err)
		_ = hs.Close()
	}
	srv.Wait()
	logger.Info("shutdown complete")
	return nil
}

func (c *cli) withPool(fn func(context.Context, *pgxpool.Pool) error) error {
	s, err := c.settings()
	if err != nil {
		return err
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, s.PgxURL())
	if err != nil {
		return fmt.Errorf("database: %w", err)
	}
	defer pool.Close()
	return fn(ctx, pool)
}

func (c *cli) withKeys(fn func(context.Context, *apikeys.Service) error) error {
	return c.withPool(func(ctx context.Context, pool *pgxpool.Pool) error {
		return fn(ctx, apikeys.New(db.New(pool)))
	})
}

func (c *cli) migrate(args []string) error {
	if err := c.parse(c.flags("migrate"), args, 0); err != nil {
		return err
	}
	return c.withPool(func(ctx context.Context, pool *pgxpool.Pool) error {
		if err := db.Migrate(ctx, pool); err != nil {
			return err
		}
		fmt.Fprintln(c.stdout, "schema up to date")
		return nil
	})
}

func (c *cli) key(args []string) error {
	if len(args) == 0 {
		fmt.Fprintf(c.stderr, "key: want create, list or revoke\n\n%s", usageText)
		return errUsage
	}
	switch args[0] {
	case "create":
		return c.keyCreate(args[1:])
	case "list":
		return c.keyList(args[1:])
	case "revoke":
		return c.keyRevoke(args[1:])
	}
	fmt.Fprintf(c.stderr, "unknown key command %q\n\n%s", args[0], usageText)
	return errUsage
}

func (c *cli) keyCreate(args []string) error {
	fs := c.flags("key create")
	var note *string
	var override *int32
	fs.Func("note", "free text saying what the key is for", func(v string) error {
		note = &v
		return nil
	})
	fs.Func("override", "requests per minute for this key, at least 1", func(v string) error {
		n, err := strconv.ParseInt(v, 10, 32)
		if err != nil {
			return errors.New("not an integer")
		}
		if n < 1 {
			return errors.New("must be at least 1")
		}
		override = new(int32(n))
		return nil
	})
	if err := c.parse(fs, args, 0); err != nil {
		return err
	}
	return c.withKeys(func(ctx context.Context, keys *apikeys.Service) error {
		plain, row, err := keys.Create(ctx, note, override)
		if err != nil {
			return err
		}
		fmt.Fprintf(c.stdout, "key id=%s prefix=%s\n", row.ID, row.KeyPrefix)
		fmt.Fprintf(c.stdout, "plaintext (one-time): %s\n", plain)
		return nil
	})
}

func (c *cli) keyList(args []string) error {
	if err := c.parse(c.flags("key list"), args, 0); err != nil {
		return err
	}
	return c.withKeys(func(ctx context.Context, keys *apikeys.Service) error {
		rows, err := keys.List(ctx)
		if err != nil {
			return err
		}
		for _, r := range rows {
			status := "active"
			if r.RevokedAt != nil {
				status = "revoked at " + pyTime(*r.RevokedAt)
			}
			note := "None"
			if r.Note != nil {
				note = pyRepr(*r.Note)
			}
			fmt.Fprintf(c.stdout, "id=%s prefix=%s note=%s [%s]\n", r.ID, r.KeyPrefix, note, status)
		}
		return nil
	})
}

func (c *cli) keyRevoke(args []string) error {
	fs := c.flags("key revoke")
	if err := c.parse(fs, args, 1); err != nil {
		return err
	}
	id := fs.Arg(0)
	return c.withKeys(func(ctx context.Context, keys *apikeys.Service) error {
		hit, err := keys.Revoke(ctx, id)
		if err != nil {
			return err
		}
		if hit == 0 {
			return fmt.Errorf("no such key: %s", id)
		}
		fmt.Fprintf(c.stdout, "revoked: %s\n", id)
		return nil
	})
}

// pyRepr formats a string as Python's repr() does, which cli.py prints for the note.
func pyRepr(s string) string {
	quote := '\''
	if strings.ContainsRune(s, '\'') && !strings.ContainsRune(s, '"') {
		quote = '"'
	}
	var b strings.Builder
	b.WriteRune(quote)
	for _, r := range s {
		switch {
		case r == '\\' || r == quote:
			b.WriteRune('\\')
			b.WriteRune(r)
		case r == '\t':
			b.WriteString(`\t`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case unicode.IsPrint(r):
			b.WriteRune(r)
		case r <= 0xff:
			fmt.Fprintf(&b, `\x%02x`, r)
		case r <= 0xffff:
			fmt.Fprintf(&b, `\u%04x`, r)
		default:
			fmt.Fprintf(&b, `\U%08x`, r)
		}
	}
	b.WriteRune(quote)
	return b.String()
}

// pyTime formats a timestamp as str() of the timezone-aware UTC datetime asyncpg returns.
func pyTime(t time.Time) string {
	t = t.UTC()
	s := t.Format("2006-01-02 15:04:05")
	if us := t.Nanosecond() / 1000; us != 0 {
		s += fmt.Sprintf(".%06d", us)
	}
	return s + "+00:00"
}

func (c *cli) discord(args []string) error {
	if len(args) == 0 {
		fmt.Fprintf(c.stderr, "discord: want register or unregister\n\n%s", usageText)
		return errUsage
	}
	switch args[0] {
	case "register":
		return c.discordPut("register", args[1:], false)
	case "unregister":
		return c.discordPut("unregister", args[1:], true)
	}
	fmt.Fprintf(c.stderr, "unknown discord command %q\n\n%s", args[0], usageText)
	return errUsage
}

func (c *cli) discordPut(name string, args []string, unregister bool) error {
	fs := c.flags("discord " + name)
	appID := fs.String("app-id", "", "application id from the Discord developer portal (required)")
	token := fs.String("token", c.getenv("DISCORD_BOT_TOKEN"), "bot token of the application (default $DISCORD_BOT_TOKEN)")
	guildHelp := "register for one server only (shows up at once)"
	if unregister {
		guildHelp = "server whose own copy of the commands goes (required)"
	}
	guildID := fs.String("guild-id", "", guildHelp)
	if err := c.parse(fs, args, 0); err != nil {
		return err
	}
	switch {
	case *appID == "":
		return c.usage(fs, "missing --app-id")
	case *token == "":
		return c.usage(fs, "missing --token and DISCORD_BOT_TOKEN")
	case unregister && *guildID == "":
		return c.usage(fs, "missing --guild-id")
	}

	commands := discord.Commands
	if unregister {
		commands = nil
	}
	client := &http.Client{Timeout: outboundTimeout}
	if err := discord.PutCommands(context.Background(), client, discordAPI, *appID, *token, *guildID, commands); err != nil {
		return err
	}
	if unregister {
		fmt.Fprintf(c.stdout, "removed the commands registered for server %s\n", *guildID)
	} else {
		fmt.Fprintf(c.stdout, "registered %d commands\n", len(commands))
	}
	return nil
}

func (c *cli) openapi(args []string) error {
	fs := c.flags("openapi")
	out := fs.String("o", "", "write to this file instead of stdout")
	if err := c.parse(fs, args, 0); err != nil {
		return err
	}
	spec, err := server.Spec(version())
	if err != nil {
		return err
	}
	if *out == "" {
		_, err = c.stdout.Write(spec)
		return err
	}
	return os.WriteFile(*out, spec, 0o644)
}

func (c *cli) healthcheck(args []string) error {
	if err := c.parse(c.flags("healthcheck"), args, 0); err != nil {
		return err
	}
	s, err := c.settings()
	if err != nil {
		return err
	}
	target, err := healthURL(s.Addr)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(target)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("health: %s", resp.Status)
	}
	return nil
}

func healthURL(addr string) (string, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "", fmt.Errorf("LINKHOP_ADDR: %w", err)
	}
	switch host {
	case "", "0.0.0.0", "::":
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port) + "/api/v1/health", nil
}

func version() string {
	if buildVersion != "" {
		return buildVersion
	}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "0.0.0"
	}
	return moduleVersion(info.Main.Version)
}

func moduleVersion(v string) string {
	if v == "" || v == "(devel)" {
		return "0.0.0"
	}
	return strings.TrimPrefix(v, "v")
}
