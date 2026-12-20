package apperr_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/paul-wtf/linkhop/backend-go/internal/apperr"
	"github.com/paul-wtf/linkhop/backend-go/internal/models"
	"github.com/paul-wtf/linkhop/backend-go/internal/urlparser"
)

func TestClassify(t *testing.T) {
	limited := apperr.New("rate_limited", 429, "rate limit exceeded")
	limited.Headers = map[string]string{"Retry-After": "12"}

	tests := []struct {
		name        string
		err         error
		wantStatus  int
		wantBody    models.ErrorBody
		wantHeaders map[string]string
	}{
		{
			name:        "app error",
			err:         limited,
			wantStatus:  429,
			wantBody:    models.ErrorBody{Code: "rate_limited", Message: "rate limit exceeded"},
			wantHeaders: map[string]string{"Retry-After": "12"},
		},
		{
			name:       "wrapped app error",
			err:        fmt.Errorf("ctx: %w", apperr.New("bad_request", 400, "nope")),
			wantStatus: 400,
			wantBody:   models.ErrorBody{Code: "bad_request", Message: "nope"},
		},
		{
			name:       "unsupported url without detail",
			err:        fmt.Errorf("x: %w", urlparser.ErrUnsupportedURL),
			wantStatus: 400,
			wantBody:   models.ErrorBody{Code: "unsupported_service", Message: "x: unsupported URL"},
		},
		{
			name:       "unsupported url carries the bare message",
			err:        urlparser.Unsupported("no matching service for host: %s", "example.com"),
			wantStatus: 400,
			wantBody:   models.ErrorBody{Code: "unsupported_service", Message: "no matching service for host: example.com"},
		},
		{
			name:       "wrapped unsupported url carries the bare message",
			err:        fmt.Errorf("convert: %w", urlparser.Unsupported("short link redirects too often")),
			wantStatus: 400,
			wantBody:   models.ErrorBody{Code: "unsupported_service", Message: "short link redirects too often"},
		},
		{
			name:       "source not found",
			err:        apperr.SourceNotFound("source not found: %s/%s/%s", "a", "b", "c"),
			wantStatus: 404,
			wantBody:   models.ErrorBody{Code: "source_unavailable", Message: "source not found: a/b/c"},
		},
		{
			name:       "wrapped source not found",
			err:        fmt.Errorf("pipeline: %w", apperr.SourceNotFound("gone")),
			wantStatus: 404,
			wantBody:   models.ErrorBody{Code: "source_unavailable", Message: "pipeline: gone"},
		},
		{
			name:       "anything else",
			err:        errors.New("boom"),
			wantStatus: 500,
			wantBody:   models.ErrorBody{Code: "server_error", Message: "boom"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			status, body, headers := apperr.Classify(tc.err)
			if status != tc.wantStatus || body != tc.wantBody {
				t.Fatalf("got %d %+v, want %d %+v", status, body, tc.wantStatus, tc.wantBody)
			}
			if len(headers) != len(tc.wantHeaders) {
				t.Fatalf("headers = %v, want %v", headers, tc.wantHeaders)
			}
			for k, v := range tc.wantHeaders {
				if headers[k] != v {
					t.Fatalf("headers = %v, want %v", headers, tc.wantHeaders)
				}
			}
		})
	}
}

func TestErrorImplementsError(t *testing.T) {
	var err error = apperr.New("c", 418, "teapot")
	if err.Error() != "teapot" {
		t.Fatalf("Error() = %q", err.Error())
	}
}

func TestSourceNotFoundErrorText(t *testing.T) {
	err := apperr.SourceNotFound("source not found: %d", 7)
	if _, ok := errors.AsType[*apperr.NotFoundError](err); !ok {
		t.Fatalf("%T is not *apperr.NotFoundError", err)
	}
	if err.Error() != "source not found: 7" {
		t.Fatalf("Error() = %q", err.Error())
	}
}
