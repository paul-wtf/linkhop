package server

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/paul-wtf/linkhop/backend-go/internal/adapters"
	"github.com/paul-wtf/linkhop/backend-go/internal/models"
)

const (
	interactionsPath = "/api/v1/discord/interactions"
	followUpPath     = "/webhooks/app1/tok1/messages/@original"
)

type discordCall struct {
	method, path, contentType string
	body                      []byte
}

type discordAPI struct {
	*httptest.Server
	mu      sync.Mutex
	calls   []discordCall
	entered chan struct{}
	gate    chan struct{}
	status  int
	once    sync.Once
}

func newDiscordAPI(t *testing.T) *discordAPI {
	t.Helper()
	api := &discordAPI{entered: make(chan struct{}, 16), status: http.StatusOK}
	api.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		api.mu.Lock()
		api.calls = append(api.calls, discordCall{r.Method, r.URL.Path, r.Header.Get("Content-Type"), body})
		gate, status := api.gate, api.status
		api.mu.Unlock()
		api.entered <- struct{}{}
		if gate != nil {
			<-gate
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{}`)
	}))
	t.Cleanup(api.Close)
	return api
}

func (a *discordAPI) hold(t *testing.T) (release func()) {
	t.Helper()
	gate := make(chan struct{})
	a.mu.Lock()
	a.gate = gate
	a.mu.Unlock()
	release = func() { a.once.Do(func() { close(gate) }) }
	t.Cleanup(release)
	return release
}

func (a *discordAPI) seen() []discordCall {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]discordCall(nil), a.calls...)
}

type discordEnv struct {
	*testEnv
	api  *discordAPI
	priv ed25519.PrivateKey
}

func newDiscordEnv(t *testing.T, mutate ...func(*Deps)) *discordEnv {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	api := newDiscordAPI(t)
	configure := func(d *Deps) {
		d.Settings.DiscordPublicKey = hex.EncodeToString(pub)
		d.DiscordAPI = api.URL
	}
	return &discordEnv{testEnv: newConvertServer(t, append([]func(*Deps){configure}, mutate...)...), api: api, priv: priv}
}

func signedRequest(body string, key ed25519.PrivateKey) *http.Request {
	req := httptest.NewRequest(http.MethodPost, interactionsPath, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	const timestamp = "1700000000"
	req.Header.Set("X-Signature-Timestamp", timestamp)
	req.Header.Set("X-Signature-Ed25519", hex.EncodeToString(ed25519.Sign(key, []byte(timestamp+body))))
	return req
}

func (e *discordEnv) post(t *testing.T, payload any) *httptest.ResponseRecorder {
	t.Helper()
	return e.do(signedRequest(marshal(t, payload), e.priv))
}

func (e *discordEnv) followUp(t *testing.T) map[string]any {
	t.Helper()
	e.srv.Wait()
	calls := e.api.seen()
	if len(calls) != 1 {
		t.Fatalf("follow-ups = %d, want 1", len(calls))
	}
	if c := calls[0]; c.method != http.MethodPatch || c.path != followUpPath || c.contentType != "application/json" {
		t.Fatalf("follow-up = %+v", c)
	}
	var body map[string]any
	if err := models.Unmarshal(calls[0].body, &body); err != nil {
		t.Fatalf("follow-up body %q: %v", calls[0].body, err)
	}
	return body
}

func command(data map[string]any) map[string]any {
	return map[string]any{"type": 2, "application_id": "app1", "token": "tok1", "locale": "de", "data": data}
}

func slashCommand(value string) map[string]any {
	return command(map[string]any{
		"type": 1, "name": "linkhop",
		"options": []any{map[string]any{"name": "link", "type": 3, "value": value}},
	})
}

func messageCommand(content string) map[string]any {
	return command(map[string]any{
		"type": 3, "name": "linkhop", "target_id": "m1",
		"resolved": map[string]any{"messages": map[string]any{"m1": map[string]any{"content": content}}},
	})
}

func embedTitle(t *testing.T, body map[string]any) string {
	t.Helper()
	embeds, ok := body["embeds"].([]any)
	if !ok || len(embeds) != 1 {
		t.Fatalf("no embed in %v", body)
	}
	return dig(t, embeds[0], "title").(string)
}

func buttonLabels(t *testing.T, body map[string]any) []string {
	t.Helper()
	var labels []string
	for _, row := range body["components"].([]any) {
		for _, b := range dig(t, row, "components").([]any) {
			labels = append(labels, dig(t, b, "label").(string))
		}
	}
	return labels
}

func wantDeferred(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"type":5}` {
		t.Fatalf("response = %d %s, want the deferred acknowledgement", rec.Code, rec.Body)
	}
}

func wantErrorCode(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d, want %d (%s)", rec.Code, status, rec.Body)
	}
	if got := decodeBody[models.ErrorResponse](t, rec).Error.Code; got != code {
		t.Fatalf("error code = %q, want %q", got, code)
	}
}

func TestDiscordInteractionsAreOffWithoutAPublicKey(t *testing.T) {
	e := newDiscordEnv(t, func(d *Deps) { d.Settings.DiscordPublicKey = "" })
	wantErrorCode(t, e.post(t, map[string]any{"type": 1}), http.StatusNotFound, "not_found")
}

func TestDiscordPingIsAnswered(t *testing.T) {
	e := newDiscordEnv(t)
	rec := e.post(t, map[string]any{"type": 1})
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"type":1}` {
		t.Fatalf("response = %d %s", rec.Code, rec.Body)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("Content-Type = %q", ct)
	}
}

func TestDiscordRefusesRequestsNotSignedByTheApplication(t *testing.T) {
	e := newDiscordEnv(t)
	_, other, _ := ed25519.GenerateKey(rand.Reader)
	body := marshal(t, map[string]any{"type": 1})

	unsigned := httptest.NewRequest(http.MethodPost, interactionsPath, strings.NewReader(`{"type":1}`))
	tampered := signedRequest(body, e.priv)
	tampered.Body = io.NopCloser(strings.NewReader(`{"type":2}`))

	for name, req := range map[string]*http.Request{
		"other key": signedRequest(body, other),
		"unsigned":  unsigned,
		"tampered":  tampered,
	} {
		t.Run(name, func(t *testing.T) {
			wantErrorCode(t, e.do(req), http.StatusUnauthorized, "invalid_signature")
		})
	}
}

func TestDiscordChecksTheSignatureBeforeParsingTheBody(t *testing.T) {
	e := newDiscordEnv(t)
	_, other, _ := ed25519.GenerateKey(rand.Reader)
	unsigned := httptest.NewRequest(http.MethodPost, interactionsPath, strings.NewReader("nope"))
	tests := []struct {
		name   string
		req    *http.Request
		status int
		code   string
	}{
		{"unsigned", unsigned, http.StatusUnauthorized, "invalid_signature"},
		{"other key", signedRequest("nope", other), http.StatusUnauthorized, "invalid_signature"},
		{"signed by the application", signedRequest("nope", e.priv), http.StatusBadRequest, "unsupported_interaction"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			wantErrorCode(t, e.do(tc.req), tc.status, tc.code)
		})
	}
}

func TestDiscordReadsAtMostOneMebibyteOfTheBody(t *testing.T) {
	e := newDiscordEnv(t)
	body := marshal(t, map[string]any{"type": 1, "padding": strings.Repeat("x", 1<<20)})
	wantErrorCode(t, e.do(signedRequest(body, e.priv)), http.StatusUnauthorized, "invalid_signature")
}

func TestDiscordRefusesOtherInteractionTypes(t *testing.T) {
	e := newDiscordEnv(t)
	for name, body := range map[string]string{
		"component":     marshal(t, map[string]any{"type": 3}),
		"no type":       `{}`,
		"not json":      `nope`,
		"not an object": `[1]`,
	} {
		t.Run(name, func(t *testing.T) {
			wantErrorCode(t, e.do(signedRequest(body, e.priv)), http.StatusBadRequest, "unsupported_interaction")
		})
	}
}

func TestDiscordInteractionsAreNotRateLimited(t *testing.T) {
	e := newDiscordEnv(t, func(d *Deps) { d.Settings.RateAnonymousPerMinute = 1 })
	for range 5 {
		if rec := e.post(t, map[string]any{"type": 1}); rec.Code != http.StatusOK {
			t.Fatalf("status = %d", rec.Code)
		}
	}
	if got := e.post(t, map[string]any{"type": 1}).Header().Get("X-RateLimit-Limit"); got != "" {
		t.Fatalf("X-RateLimit-Limit = %q", got)
	}
}

func TestDiscordSlashCommandDefersAndThenPostsTheLinks(t *testing.T) {
	e := newDiscordEnv(t)
	req := signedRequest(marshal(t, slashCommand(nightcallURL)), e.priv)
	req.Host = "hop.test"
	wantDeferred(t, e.do(req))

	body := e.followUp(t)
	embed := dig(t, body["embeds"].([]any)[0]).(jsonObject)
	if embed["title"] != "Nightcall · Kavinsky" {
		t.Fatalf("title = %v", embed["title"])
	}
	description := embed["description"].(string)
	for _, want := range []string{"[Tidal](https://tidal.com/track/1)", "[Spotify](https://open.spotify.com/track/sp1)"} {
		if !strings.Contains(description, want) {
			t.Errorf("description %q lacks %q", description, want)
		}
	}
	if strings.Contains(description, "Deezer") {
		t.Errorf("description lists a service without a match: %q", description)
	}
	if got := strings.Join(buttonLabels(t, body), ","); got != "Tidal,Spotify,Alle Dienste" {
		t.Fatalf("buttons = %s", got)
	}
	buttons := dig(t, body["components"].([]any)[0], "components").([]any)
	if got := dig(t, buttons[2], "url"); got != "http://hop.test/c/s00001" {
		t.Fatalf("share button url = %v", got)
	}
	if embed["url"] != "http://hop.test/c/s00001" {
		t.Fatalf("embed url = %v", embed["url"])
	}
	if !strings.Contains(e.srv.Metrics.Render(), `linkhop_discord_commands_total{command="slash",status="ok"} 1`) {
		t.Fatalf("metrics:\n%s", e.srv.Metrics.Render())
	}
}

func TestDiscordSlashCommandFromADirectMessageIsAnswered(t *testing.T) {
	e := newDiscordEnv(t)
	payload := slashCommand(nightcallURL)
	payload["context"] = 1
	payload["user"] = map[string]any{"id": "u1"}
	payload["authorizing_integration_owners"] = map[string]any{"1": "u1"}
	wantDeferred(t, e.post(t, payload))
	if got := embedTitle(t, e.followUp(t)); got != "Nightcall · Kavinsky" {
		t.Fatalf("title = %q", got)
	}
}

func TestDiscordMessageCommandConvertsTheFirstLinkInTheMessage(t *testing.T) {
	e := newDiscordEnv(t)
	wantDeferred(t, e.post(t, messageCommand("hört mal rein: https://tidal.com/track/1 und https://example.com/x")))
	if got := embedTitle(t, e.followUp(t)); got != "Nightcall · Kavinsky" {
		t.Fatalf("title = %q", got)
	}
	if !strings.Contains(e.srv.Metrics.Render(), `linkhop_discord_commands_total{command="message",status="ok"} 1`) {
		t.Fatalf("metrics:\n%s", e.srv.Metrics.Render())
	}
}

func TestDiscordMessageCommandSkipsNonMusicURLsAndStripsAngleBrackets(t *testing.T) {
	e := newDiscordEnv(t)
	wantDeferred(t, e.post(t, messageCommand("siehe https://example.com/blog und <https://tidal.com/track/1>!")))
	if got := embedTitle(t, e.followUp(t)); got != "Nightcall · Kavinsky" {
		t.Fatalf("title = %q", got)
	}
}

func TestDiscordMessageCommandRecognizesASpotifyURI(t *testing.T) {
	tidal, spotify, deezer := convertStubs()
	spotify.resolve = resolvingTo(nightcall())
	e := newDiscordEnv(t, withAdapters(tidal, spotify, deezer))
	wantDeferred(t, e.post(t, messageCommand("check https://example.com or spotify:track:6habFhsOp2NvshLv26DqMb.")))
	if got := embedTitle(t, e.followUp(t)); got != "Nightcall · Kavinsky" {
		t.Fatalf("title = %q", got)
	}
}

func TestDiscordMessagesWithoutAMusicLinkGetAPlainAnswer(t *testing.T) {
	for name, content := range map[string]string{
		"no link":          "kein link hier",
		"only other links": "nur https://example.com/blog",
	} {
		t.Run(name, func(t *testing.T) {
			e := newDiscordEnv(t)
			e.post(t, messageCommand(content))
			body := e.followUp(t)
			if _, ok := body["embeds"]; ok {
				t.Fatalf("body has embeds: %v", body)
			}
			if body["content"] != "In dieser Nachricht steht kein Musik-Link." {
				t.Fatalf("content = %v", body["content"])
			}
			if !strings.Contains(e.srv.Metrics.Render(), `command="message",status="no_link"} 1`) {
				t.Fatalf("metrics:\n%s", e.srv.Metrics.Render())
			}
		})
	}
}

func TestDiscordBlankSlashLinkGetsTheNoLinkAnswer(t *testing.T) {
	e := newDiscordEnv(t)
	e.post(t, slashCommand("  \u00a0 "))
	if got := e.followUp(t)["content"]; got != "In dieser Nachricht steht kein Musik-Link." {
		t.Fatalf("content = %v", got)
	}
}

func TestDiscordAnUnsupportedLinkIsAnsweredInTheCallersLanguage(t *testing.T) {
	e := newDiscordEnv(t)
	payload := slashCommand("https://example.com/x")
	payload["locale"] = "en-US"
	e.post(t, payload)
	body := e.followUp(t)
	if body["content"] != "linkhop does not know this link." {
		t.Fatalf("content = %v", body["content"])
	}
	if !strings.Contains(e.srv.Metrics.Render(), `status="unsupported"} 1`) {
		t.Fatalf("metrics:\n%s", e.srv.Metrics.Render())
	}
}

func TestDiscordAMissingSourceIsAnswered(t *testing.T) {
	tidal, spotify, deezer := convertStubs()
	tidal.resolve = resolvingTo(nil)
	e := newDiscordEnv(t, withAdapters(tidal, spotify, deezer))
	e.post(t, slashCommand(nightcallURL))
	if got := e.followUp(t)["content"]; got != "Zu diesem Link wurde nichts gefunden." {
		t.Fatalf("content = %v", got)
	}
	if !strings.Contains(e.srv.Metrics.Render(), `status="not_found"} 1`) {
		t.Fatalf("metrics:\n%s", e.srv.Metrics.Render())
	}
}

func TestDiscordAQueryWithoutASearchableServiceIsNotFound(t *testing.T) {
	e := newDiscordEnv(t)
	e.post(t, slashCommand("Kavinsky Nightcall"))
	if got := e.followUp(t)["content"]; got != "Zu diesem Link wurde nichts gefunden." {
		t.Fatalf("content = %v", got)
	}
}

func TestDiscordAFailedConversionIsAnswered(t *testing.T) {
	tidal, spotify, deezer := convertStubs()
	tidal.resolve = func(context.Context, adapters.ParsedURL) (*models.ResolvedContent, error) {
		return nil, errors.New("upstream down")
	}
	e := newDiscordEnv(t, withAdapters(tidal, spotify, deezer))
	e.post(t, slashCommand(nightcallURL))
	if got := e.followUp(t)["content"]; got != "Die Konvertierung ist fehlgeschlagen." {
		t.Fatalf("content = %v", got)
	}
	if !strings.Contains(e.srv.Metrics.Render(), `status="error"} 1`) {
		t.Fatalf("metrics:\n%s", e.srv.Metrics.Render())
	}
}

type searchableAdapter struct {
	*fakeAdapter
	hits []models.ResolvedContent
	err  error
}

func (a *searchableAdapter) TextSearch(context.Context, string) ([]models.ResolvedContent, error) {
	return a.hits, a.err
}

var nightcallHit = []models.ResolvedContent{*nightcall()}

func TestDiscordSlashCommandSupportsTextSearch(t *testing.T) {
	tidal, spotify, _ := convertStubs()
	deezer := &searchableAdapter{fakeAdapter: newFakeAdapter("deezer"), hits: nightcallHit}
	e := newDiscordEnv(t, withAdapters(tidal, spotify, deezer))
	wantDeferred(t, e.post(t, slashCommand("Kavinsky Nightcall")))
	body := e.followUp(t)
	if got := embedTitle(t, body); got != "Nightcall · Kavinsky" {
		t.Fatalf("title = %q", got)
	}
	if n := len(buttonLabels(t, body)); n < 2 {
		t.Fatalf("buttons = %d", n)
	}
}

func TestDiscordTextSearchFallsThroughToTheNextSearchableService(t *testing.T) {
	tidal, spotify, _ := convertStubs()
	deezer := &searchableAdapter{fakeAdapter: newFakeAdapter("deezer")}
	apple := &searchableAdapter{fakeAdapter: newFakeAdapter("apple_music"), hits: nightcallHit}
	e := newDiscordEnv(t, withAdapters(tidal, spotify, deezer, apple))
	e.post(t, slashCommand("Kavinsky Nightcall"))
	if got := embedTitle(t, e.followUp(t)); got != "Nightcall · Kavinsky" {
		t.Fatalf("title = %q", got)
	}
}

func TestDiscordFailedTextSearchIsAnsweredAsAFailure(t *testing.T) {
	tidal, spotify, _ := convertStubs()
	deezer := &searchableAdapter{fakeAdapter: newFakeAdapter("deezer"), err: errors.New("search down")}
	e := newDiscordEnv(t, withAdapters(tidal, spotify, deezer))
	e.post(t, slashCommand("Kavinsky Nightcall"))
	if got := e.followUp(t)["content"]; got != "Die Konvertierung ist fehlgeschlagen." {
		t.Fatalf("content = %v", got)
	}
}

func TestDiscordFollowUpRecoversFromAPanicAndStillAnswers(t *testing.T) {
	e := newDiscordEnv(t, func(d *Deps) { d.Shares = panickingShares{d.Shares} })
	wantDeferred(t, e.post(t, slashCommand(nightcallURL)))

	if got := e.followUp(t)["content"]; got != "Die Konvertierung ist fehlgeschlagen." {
		t.Fatalf("content = %v", got)
	}
	logs := e.logs.String()
	for _, want := range []string{"share store exploded", "panickingShares.GetOrCreateShortID", "goroutine"} {
		if !strings.Contains(logs, want) {
			t.Errorf("logs lack %q:\n%s", want, logs)
		}
	}
	if !strings.Contains(e.srv.Metrics.Render(), `status="error"} 1`) {
		t.Fatalf("metrics:\n%s", e.srv.Metrics.Render())
	}
}

func TestDiscordLogsAFollowUpDiscordRefused(t *testing.T) {
	e := newDiscordEnv(t)
	e.api.mu.Lock()
	e.api.status = http.StatusNotFound
	e.api.mu.Unlock()
	e.post(t, slashCommand(nightcallURL))
	e.followUp(t)
	if !strings.Contains(e.logs.String(), "discord follow-up failed") {
		t.Fatalf("logs:\n%s", e.logs.String())
	}
}

func TestFollowUpSurvivesRequestEnd(t *testing.T) {
	gate := make(chan struct{})
	tidal, spotify, deezer := convertStubs()
	tidal.resolve = func(ctx context.Context, _ adapters.ParsedURL) (*models.ResolvedContent, error) {
		<-gate
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return nightcall(), nil
	}
	e := newDiscordEnv(t, withAdapters(tidal, spotify, deezer))

	ctx, cancel := context.WithCancel(context.Background())
	req := signedRequest(marshal(t, slashCommand(nightcallURL)), e.priv).WithContext(ctx)
	req.Host = "hop.test"
	req.Header.Set("X-Forwarded-Proto", "https")
	req.RemoteAddr = "127.0.0.1:4711"
	rec := e.do(req)
	wantDeferred(t, rec)
	cancel()
	if ctx.Err() == nil {
		t.Fatal("request context still live")
	}
	if n := len(e.api.seen()); n != 0 {
		t.Fatalf("follow-up arrived before the conversion finished: %d", n)
	}
	close(gate)

	body := e.followUp(t)
	if got := embedTitle(t, body); got != "Nightcall · Kavinsky" {
		t.Fatalf("follow-up = %v", body)
	}
	buttons := dig(t, body["components"].([]any)[0], "components").([]any)
	if got := dig(t, buttons[len(buttons)-1], "url"); got != "https://hop.test/c/s00001" {
		t.Fatalf("share url = %v, want the origin of the original request", got)
	}
}

func TestDiscordFollowUpHasAFiveMinuteBudget(t *testing.T) {
	var deadline time.Time
	tidal, spotify, deezer := convertStubs()
	tidal.resolve = func(ctx context.Context, _ adapters.ParsedURL) (*models.ResolvedContent, error) {
		deadline, _ = ctx.Deadline()
		return nightcall(), nil
	}
	e := newDiscordEnv(t, withAdapters(tidal, spotify, deezer))
	start := time.Now()
	e.post(t, slashCommand(nightcallURL))
	e.followUp(t)
	if budget := deadline.Sub(start); budget < 4*time.Minute+50*time.Second || budget > 5*time.Minute+10*time.Second {
		t.Fatalf("budget = %v, want about five minutes", budget)
	}
}

func TestWaitBlocksUntilFollowUpDone(t *testing.T) {
	e := newDiscordEnv(t)
	release := e.api.hold(t)
	wantDeferred(t, e.post(t, slashCommand(nightcallURL)))

	select {
	case <-e.api.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the follow-up never reached Discord")
	}
	done := make(chan struct{})
	go func() {
		e.srv.Wait()
		close(done)
	}()
	select {
	case <-done:
		t.Fatal("Wait returned while the follow-up was still in flight")
	case <-time.After(100 * time.Millisecond):
	}
	release()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Wait did not return after the follow-up finished")
	}
}
