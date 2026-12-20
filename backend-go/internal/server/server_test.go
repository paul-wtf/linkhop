package server

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/paul-wtf/linkhop/backend-go/internal/apperr"
	"github.com/paul-wtf/linkhop/backend-go/internal/models"
	"github.com/paul-wtf/linkhop/backend-go/internal/urlparser"
)

func TestHandleMapsErrors(t *testing.T) {
	env := newTestServer(t)
	routes := map[string]error{
		"/raise-app":         apperr.New("test_error", 418, "I am a teapot"),
		"/raise-unsupported": &urlparser.UnsupportedError{Msg: "bad url"},
		"/raise-not-found":   apperr.SourceNotFound("spotify/track/xyz"),
		"/raise-other":       errors.New("some_internal_key"),
		"/raise-wrapped":     fmt.Errorf("convert: %w", apperr.New("share_not_found", 404, "no such share")),
	}
	for path, err := range routes {
		env.srv.handle("GET "+path, func(http.ResponseWriter, *http.Request) error { return err })
	}

	tests := []struct {
		path   string
		status int
		body   models.ErrorBody
	}{
		{"/raise-app", 418, models.ErrorBody{Code: "test_error", Message: "I am a teapot"}},
		{"/raise-unsupported", 400, models.ErrorBody{Code: "unsupported_service", Message: "bad url"}},
		{"/raise-not-found", 404, models.ErrorBody{Code: "source_unavailable", Message: "spotify/track/xyz"}},
		{"/raise-other", 500, models.ErrorBody{Code: "server_error", Message: "internal server error"}},
		{"/raise-wrapped", 404, models.ErrorBody{Code: "share_not_found", Message: "no such share"}},
	}
	for _, tc := range tests {
		t.Run(tc.path, func(t *testing.T) {
			rec := env.get(tc.path)
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d", rec.Code, tc.status)
			}
			if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
				t.Errorf("Content-Type = %q", ct)
			}
			got := decodeBody[models.ErrorResponse](t, rec)
			if got.Error != tc.body {
				t.Errorf("body = %+v, want %+v", got.Error, tc.body)
			}
		})
	}
}

func TestHandleLogsServerErrorsWithRequestID(t *testing.T) {
	env := newTestServer(t)
	env.srv.handle("GET /boom", func(http.ResponseWriter, *http.Request) error {
		return errors.New("database exploded")
	})

	rec := env.get("/boom", "X-Request-ID", "req-123")
	if rec.Code != 500 {
		t.Fatalf("status = %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "database exploded") {
		t.Errorf("internal error text leaked to the client: %s", rec.Body)
	}
	var found bool
	for line := range strings.Lines(env.logs.String()) {
		if strings.Contains(line, "database exploded") {
			found = true
			if !strings.Contains(line, `"request_id":"req-123"`) || !strings.Contains(line, `"level":"ERROR"`) {
				t.Errorf("error log line lacks request id or level: %s", line)
			}
		}
	}
	if !found {
		t.Errorf("error not logged:\n%s", env.logs)
	}
}

func TestHandleSendsErrorHeaders(t *testing.T) {
	env := newTestServer(t)
	env.srv.handle("GET /limited", func(http.ResponseWriter, *http.Request) error {
		return &apperr.Error{Code: "rate_limited", Status: 429, Message: "rate limit exceeded", Headers: map[string]string{"Retry-After": "7"}}
	})
	rec := env.get("/limited")
	if rec.Code != 429 || rec.Header().Get("Retry-After") != "7" {
		t.Fatalf("status = %d, Retry-After = %q", rec.Code, rec.Header().Get("Retry-After"))
	}
}

func TestHandleDoesNotWriteErrorAfterResponseStarted(t *testing.T) {
	env := newTestServer(t)
	env.srv.handle("GET /stream", func(w http.ResponseWriter, _ *http.Request) error {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, "event: source\n\n")
		return errors.New("adapter went away")
	})
	rec := env.get("/stream")
	if rec.Code != 200 || rec.Body.String() != "event: source\n\n" {
		t.Fatalf("status = %d, body = %q", rec.Code, rec.Body)
	}
	if !strings.Contains(env.logs.String(), "adapter went away") {
		t.Errorf("error not logged:\n%s", env.logs)
	}
}

func TestValidationError422(t *testing.T) {
	env := newTestServer(t)
	env.srv.handle("GET /search", func(w http.ResponseWriter, r *http.Request) error {
		q, err := requiredString(r.URL.Query(), "q", 2, 100)
		if err != nil {
			return err
		}
		return writeJSON(w, http.StatusOK, map[string]string{"q": q})
	})

	tests := []struct {
		target  string
		status  int
		message string
	}{
		{"/search", 422, "q: field required"},
		{"/search?q=a", 422, "q: string should have at least 2 characters"},
		{"/search?q=" + strings.Repeat("x", 101), 422, "q: string should have at most 100 characters"},
		{"/search?q=ab", 200, ""},
	}
	for _, tc := range tests {
		rec := env.get(tc.target)
		if rec.Code != tc.status {
			t.Fatalf("%s: status = %d, want %d", tc.target, rec.Code, tc.status)
		}
		if tc.status != 422 {
			continue
		}
		want := `{"error":{"code":"invalid_request","message":"` + tc.message + `"}}`
		if got := strings.TrimSpace(rec.Body.String()); got != want {
			t.Errorf("%s: body = %s, want %s", tc.target, got, want)
		}
	}
}

func TestStringParams(t *testing.T) {
	q := url.Values{"title": {"first", "Ünïcødé"}, "empty": {""}}

	if got, err := requiredString(q, "title", 1, 7); err != nil || got != "Ünïcødé" {
		t.Errorf("requiredString counts characters and takes the last value: %q, %v", got, err)
	}
	if got, err := requiredString(q, "empty", 0, 0); err != nil || got != "" {
		t.Errorf("requiredString without bounds: %q, %v", got, err)
	}
	if _, err := requiredString(q, "empty", 1, 0); errMessage(err) != "empty: string should have at least 1 character" {
		t.Errorf("requiredString min 1: %v", err)
	}

	if got, err := optionalString(q, "missing", 1, 200); err != nil || got != nil {
		t.Errorf("optionalString missing: %v, %v", got, err)
	}
	if got, err := optionalString(q, "title", 1, 200); err != nil || got == nil || *got != "Ünïcødé" {
		t.Errorf("optionalString present: %v, %v", got, err)
	}
	if _, err := optionalString(q, "empty", 1, 200); errMessage(err) != "empty: string should have at least 1 character" {
		t.Errorf("optionalString min: %v", err)
	}
	if _, err := optionalString(url.Values{"album": {strings.Repeat("a", 201)}}, "album", 0, 200); errMessage(err) != "album: string should have at most 200 characters" {
		t.Errorf("optionalString max: %v", err)
	}
}

func TestEnumParam(t *testing.T) {
	allowed := []string{"track", "album", "artist"}
	if got, err := enum(url.Values{}, "type", "track", allowed...); err != nil || got != "track" {
		t.Errorf("default: %q, %v", got, err)
	}
	if got, err := enum(url.Values{"type": {"album"}}, "type", "track", allowed...); err != nil || got != "album" {
		t.Errorf("allowed: %q, %v", got, err)
	}
	_, err := enum(url.Values{"type": {"podcast"}}, "type", "track", allowed...)
	if got := errMessage(err); got != "type: input should be 'track', 'album' or 'artist'" {
		t.Errorf("disallowed: %q", got)
	}
}

func TestIntRangeParam(t *testing.T) {
	tests := []struct {
		raw     []string
		want    int
		message string
	}{
		{nil, 50, ""},
		{[]string{"1"}, 1, ""},
		{[]string{"200"}, 200, ""},
		{[]string{"0"}, 0, "limit: input should be greater than or equal to 1"},
		{[]string{"201"}, 0, "limit: input should be less than or equal to 200"},
		{[]string{"ten"}, 0, "limit: input should be a valid integer"},
	}
	for _, tc := range tests {
		q := url.Values{}
		if tc.raw != nil {
			q["limit"] = tc.raw
		}
		got, err := intRange(q, "limit", 50, 1, 200)
		if errMessage(err) != tc.message {
			t.Errorf("%v: error %q, want %q", tc.raw, errMessage(err), tc.message)
		}
		if tc.message == "" && got != tc.want {
			t.Errorf("%v: got %d, want %d", tc.raw, got, tc.want)
		}
	}
}

func TestBoolParamUsesPydanticTruthySet(t *testing.T) {
	for _, raw := range []string{"1", "true", "True", "on", "ON", "yes", "t", "y"} {
		if got, err := boolParam(url.Values{"share": {raw}}, "share"); err != nil || !got {
			t.Errorf("%q: %v, %v", raw, got, err)
		}
	}
	for _, raw := range []string{"0", "false", "FALSE", "off", "no", "f", "n"} {
		if got, err := boolParam(url.Values{"share": {raw}}, "share"); err != nil || got {
			t.Errorf("%q: %v, %v", raw, got, err)
		}
	}
	if got, err := boolParam(url.Values{}, "share"); err != nil || got {
		t.Errorf("missing: %v, %v", got, err)
	}
	for _, raw := range []string{"", "maybe", "2"} {
		if _, err := boolParam(url.Values{"share": {raw}}, "share"); errMessage(err) != "share: input should be a valid boolean" {
			t.Errorf("%q: %v", raw, err)
		}
	}
}

func errMessage(err error) string {
	if err == nil {
		return ""
	}
	status, body, _ := apperr.Classify(err)
	if status != 422 || body.Code != "invalid_request" {
		return fmt.Sprintf("unexpected %d %s", status, body.Code)
	}
	return body.Message
}
