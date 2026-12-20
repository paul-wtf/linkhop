package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/paul-wtf/linkhop/backend-go/internal/adapters"
	"github.com/paul-wtf/linkhop/backend-go/internal/apikeys"
	"github.com/paul-wtf/linkhop/backend-go/internal/apperr"
	"github.com/paul-wtf/linkhop/backend-go/internal/cache"
	"github.com/paul-wtf/linkhop/backend-go/internal/config"
	"github.com/paul-wtf/linkhop/backend-go/internal/db"
	"github.com/paul-wtf/linkhop/backend-go/internal/metrics"
	"github.com/paul-wtf/linkhop/backend-go/internal/models"
	"github.com/paul-wtf/linkhop/backend-go/internal/ratelimit"
)

type ShareStore interface {
	GetOrCreateShortID(ctx context.Context, src db.ConversionSource) (string, error)
	LookupConversion(ctx context.Context, shortID string) (db.Conversion, error)
	PeekConversion(ctx context.Context, shortID string) (db.Conversion, error)
}

type KeyVerifier interface {
	Verify(ctx context.Context, presented string) (*db.APIKey, error)
}

var (
	_ ShareStore  = (*db.Queries)(nil)
	_ KeyVerifier = (*apikeys.Service)(nil)
)

type Deps struct {
	Settings config.Settings
	Adapters *adapters.Registry
	Cache    *cache.Cache
	Limiter  *ratelimit.Limiter
	Keys     KeyVerifier
	Shares   ShareStore
	PingDB   func(context.Context) error
	HTTP     *http.Client
	Metrics  *metrics.Registry
	Logger   *slog.Logger
	Version  string

	DiscordAPI string
}

type Server struct {
	Deps

	mux     *http.ServeMux
	methods []string
	root    http.Handler
	proxies proxyTrust
	cors    corsPolicy
	spec    func() ([]byte, error)
	shell   shellCache
	wg      sync.WaitGroup
}

func New(d Deps) *Server {
	if d.Logger == nil {
		d.Logger = slog.New(slog.DiscardHandler)
	}
	if d.Metrics == nil {
		d.Metrics = metrics.New()
	}
	s := &Server{
		Deps:    d,
		mux:     http.NewServeMux(),
		proxies: newProxyTrust(d.Settings.ForwardedAllowIPs),
		cors:    newCORSPolicy(d.Settings.CORSAllowOrigins),
		spec:    sync.OnceValues(func() ([]byte, error) { return Spec(d.Version) }),
	}
	s.routes()
	s.root = s.middleware(s.mux)
	return s
}

func (s *Server) middleware(next http.Handler) http.Handler {
	return s.proxyHeaders(s.requestID(s.accessLog(s.recoverPanics(s.corsHeaders(next)))))
}

func (s *Server) routes() {
	s.handle("GET /api/v1/health", s.health)
	s.handle("GET /api/v1/services", s.services)
	s.handle("GET /api/v1/metrics", s.metrics)
	s.handle("GET /api/v1/opensearch.xml", s.openSearch)
	s.handle("GET /api/v1/openapi.json", s.openAPI)
	s.handle("GET /api/v1/convert", s.convertRoute, withRateLimit())
	s.handle("GET /api/v1/convert/stream", s.convertStream, withRateLimit())
	s.handle("GET /api/v1/c/{short_id}", s.openShare, withRateLimit())
	s.handle("GET /api/v1/search", s.searchRoute, withRateLimit())
	s.handle("GET /api/v1/match", s.matchRoute, withRateLimit())
	s.handle("POST /api/v1/convert/batch", s.batchRoute, withRateLimit())
	s.handle("GET /api/v1/playlist/stream", s.playlistStream, withRateLimit())
	s.handle("GET /api/v1/playlist", s.playlistRoute, withRateLimit())
	s.handle("GET /api/v1/oembed", s.oembed)
	s.handle("GET /c/{short_id}/og.png", s.shareOGImage)
	s.handle("GET /c/{short_id}/{service}", s.shareServiceRoute, withRateLimit())
	s.handle("GET /c/{short_id}", s.sharePage)
	s.handle("GET /go/{service}", s.goRoute, withRateLimit())
	s.handle("GET /match", s.matchRedirect, withRateLimit())
	s.handle("POST /api/v1/discord/interactions", s.discordInteractions)
	for _, pattern := range apiFallbackPatterns {
		s.handle(pattern, s.apiFallback)
	}
}

// "/api" is registered on its own because the mux would otherwise redirect it to the "/api/" subtree.
var apiFallbackPatterns = []string{"/api", "/api/"}

// The mux only reaches these patterns when no route matches the path for this method, so another method matching it means 405.
func (s *Server) apiFallback(w http.ResponseWriter, r *http.Request) error {
	var allow []string
	for _, method := range s.methods {
		probe := r.WithContext(r.Context())
		probe.Method = method
		if _, pattern := s.mux.Handler(probe); !slices.Contains(apiFallbackPatterns, pattern) {
			allow = append(allow, method)
		}
	}
	if len(allow) == 0 {
		return apperr.New("not_found", http.StatusNotFound, "Not Found")
	}
	return &apperr.Error{
		Code:    "method_not_allowed",
		Status:  http.StatusMethodNotAllowed,
		Message: "Method Not Allowed",
		Headers: map[string]string{"Allow": strings.Join(allow, ", ")},
	}
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.root.ServeHTTP(w, r)
}

func (s *Server) Wait() {
	s.wg.Wait()
}

type handler func(w http.ResponseWriter, r *http.Request) error

type route struct {
	rateLimited bool
}

type routeOpt func(*route)

func withRateLimit() routeOpt {
	return func(rt *route) { rt.rateLimited = true }
}

func (s *Server) handle(pattern string, h handler, opts ...routeOpt) {
	var rt route
	for _, opt := range opts {
		opt(&rt)
	}
	method, _, hasMethod := strings.Cut(pattern, " ")
	if hasMethod && !slices.Contains(s.methods, method) {
		s.methods = append(s.methods, method)
		slices.Sort(s.methods)
	}
	s.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		rec := &responseRecorder{ResponseWriter: w}
		// ServeMux lets a GET pattern answer HEAD too; FastAPI routes did not.
		if method == http.MethodGet && r.Method == http.MethodHead {
			s.writeError(rec, r, &apperr.Error{
				Code:    "method_not_allowed",
				Status:  http.StatusMethodNotAllowed,
				Message: "Method Not Allowed",
				Headers: map[string]string{"Allow": method},
			})
			return
		}
		if rt.rateLimited {
			if err := s.enforceRateLimit(rec, r); err != nil {
				s.writeError(rec, r, err)
				return
			}
		}
		if err := h(rec, r); err != nil {
			s.writeError(rec, r, err)
		}
	})
}

func (s *Server) writeError(rec *responseRecorder, r *http.Request, err error) {
	status, body, headers := apperr.Classify(err)
	started := rec.started()
	switch {
	case status == http.StatusInternalServerError:
		body.Message = "internal server error"
		level, msg := slog.LevelError, "request failed"
		if errors.Is(err, errClientGone) || errors.Is(err, context.Canceled) && r.Context().Err() != nil {
			level, msg = slog.LevelInfo, "request aborted"
		}
		s.Logger.Log(r.Context(), level, msg, "method", r.Method, "path", r.URL.Path, "error", err)
	case started:
		s.Logger.ErrorContext(r.Context(), "error after response started", "method", r.Method, "path", r.URL.Path, "error", err)
	}
	if started {
		return
	}
	for name, value := range headers {
		rec.Header().Set(name, value)
	}
	if err := writeJSON(rec, status, models.ErrorResponse{Error: body}); err != nil {
		s.Logger.ErrorContext(r.Context(), "writing error body", "error", err)
	}
}

var serverErrorBody = []byte(`{"error":{"code":"server_error","message":"internal server error"}}`)

func writeJSON(w http.ResponseWriter, status int, v any) error {
	body, err := models.Marshal(v)
	if err != nil {
		status, body = http.StatusInternalServerError, serverErrorBody
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
	return err
}
