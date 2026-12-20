package discord_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/paul-wtf/linkhop/backend-go/internal/discord"
	"github.com/paul-wtf/linkhop/backend-go/internal/models"
)

func name(id string) string {
	return map[string]string{"tidal": "Tidal", "spotify": "Spotify", "deezer": "Deezer"}[id]
}

func newKey(t *testing.T) (ed25519.PrivateKey, string) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return priv, hex.EncodeToString(pub)
}

func sign(priv ed25519.PrivateKey, timestamp string, body []byte) string {
	return hex.EncodeToString(ed25519.Sign(priv, append([]byte(timestamp), body...)))
}

func TestVerify(t *testing.T) {
	priv, pub := newKey(t)
	_, otherPub := newKey(t)
	body := []byte(`{"type":1}`)
	sig := sign(priv, "1700000000", body)

	tests := []struct {
		name      string
		pub, sig  string
		timestamp string
		body      []byte
		want      bool
	}{
		{"valid", pub, sig, "1700000000", body, true},
		{"other key", otherPub, sig, "1700000000", body, false},
		{"other timestamp", pub, sig, "1700000001", body, false},
		{"other body", pub, sig, "1700000000", []byte(`{"type":2}`), false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := discord.Verify(tc.pub, tc.sig, tc.timestamp, tc.body); got != tc.want {
				t.Fatalf("Verify = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestVerifyRejectsGarbage(t *testing.T) {
	priv, pub := newKey(t)
	body := []byte(`{"type":1}`)
	sig := sign(priv, "1", body)

	tests := []struct {
		name     string
		pub, sig string
	}{
		{"odd-length key", pub[:63], sig},
		{"odd-length signature", pub, sig[:127]},
		{"31-byte key", pub[:62], sig},
		{"33-byte key", pub + "00", sig},
		{"empty key", "", sig},
		{"empty signature", pub, ""},
		{"63-byte signature", pub, sig[:126]},
		{"not hex key", strings.Repeat("zz", 32), sig},
		{"not hex signature", pub, strings.Repeat("zz", 64)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if discord.Verify(tc.pub, tc.sig, "1", body) {
				t.Fatal("Verify accepted garbage")
			}
		})
	}
}

func canonical(t *testing.T, v any) any {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// testdata/commands.json is the JSON dump of COMMANDS in backend/src/linkhop/routes/discord.py. fastapi is not installed here, so the literal was evaluated from the source file with ast.
func TestCommandsMatchPython(t *testing.T) {
	raw, err := os.ReadFile("testdata/commands.json")
	if err != nil {
		t.Fatal(err)
	}
	var want any
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	if got := canonical(t, discord.Commands); !reflect.DeepEqual(got, want) {
		t.Fatalf("Commands = %v\nwant %v", got, want)
	}
}

func TestTexts(t *testing.T) {
	for locale, want := range map[string]string{
		"de":    "Alle Dienste",
		"de-AT": "Alle Dienste",
		"en-US": "All services",
		"fr":    "All services",
		"":      "All services",
	} {
		if got := discord.Texts(locale)["share_button"]; got != want {
			t.Errorf("Texts(%q)[share_button] = %q, want %q", locale, got, want)
		}
	}
	for _, locale := range []string{"de", "en"} {
		texts := discord.Texts(locale)
		for _, key := range []string{"no_link", "unsupported", "not_found", "failed", "share_button"} {
			if texts[key] == "" {
				t.Errorf("Texts(%q) has no %q", locale, key)
			}
		}
	}
}

func isMusic(u string) bool {
	return strings.HasPrefix(u, "https://tidal.com/") || strings.HasPrefix(u, "spotify:track:")
}

func TestLinkOf(t *testing.T) {
	message := func(content string) map[string]any {
		return map[string]any{
			"type": float64(3), "target_id": "m1",
			"resolved": map[string]any{"messages": map[string]any{"m1": map[string]any{"content": content}}},
		}
	}
	slash := func(options ...any) map[string]any {
		return map[string]any{"type": float64(1), "options": options}
	}
	option := func(v any) map[string]any { return map[string]any{"name": "link", "type": float64(3), "value": v} }

	tests := []struct {
		name string
		data map[string]any
		want string
		ok   bool
	}{
		{"slash option", slash(option("https://tidal.com/track/1")), "https://tidal.com/track/1", true},
		{"slash option is not checked for music", slash(option("Kavinsky Nightcall")), "Kavinsky Nightcall", true},
		{"slash without options", map[string]any{"type": float64(1)}, "", false},
		{"slash with empty options", slash(), "", false},
		{"slash option without a value", slash(map[string]any{"name": "link"}), "", false},
		{"slash option that is not a string", slash(option(float64(7))), "", false},
		{"message first music link", message("hört mal rein: https://tidal.com/track/1 und https://example.com/x"), "https://tidal.com/track/1", true},
		{"message skips non-music urls", message("siehe https://example.com/blog und https://tidal.com/track/2"), "https://tidal.com/track/2", true},
		{"message strips angle brackets and punctuation", message("<https://tidal.com/track/1>!"), "https://tidal.com/track/1", true},
		{"message strips every trailing punctuation mark", message("(https://tidal.com/track/1)).,!?\"'"), "https://tidal.com/track/1", true},
		{"message spotify uri", message("check https://example.com or spotify:track:6habFhsOp2NvshLv26DqMb."), "spotify:track:6habFhsOp2NvshLv26DqMb", true},
		{"message ends the link at unicode whitespace", message("https://tidal.com/track/1 und mehr"), "https://tidal.com/track/1", true},
		{"message ends the link at a unit separator", message("https://tidal.com/track/1\x1fmehr"), "https://tidal.com/track/1", true},
		{"message with a bare scheme", message("https:// https://tidal.com/track/3"), "https://tidal.com/track/3", true},
		{"message without links", message("kein link hier"), "", false},
		{"message with only non-music links", message("nur https://example.com/blog"), "", false},
		{"message that is not resolved", map[string]any{"type": float64(3), "target_id": "m1"}, "", false},
		{"message with another target id", map[string]any{
			"type": float64(3), "target_id": "m2",
			"resolved": map[string]any{"messages": map[string]any{"m1": map[string]any{"content": "https://tidal.com/track/1"}}},
		}, "", false},
		{"message with malformed resolved data", map[string]any{"type": float64(3), "target_id": "m1", "resolved": "x"}, "", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := discord.LinkOf(tc.data, isMusic)
			if got != tc.want || ok != tc.ok {
				t.Fatalf("LinkOf = %q, %v, want %q, %v", got, ok, tc.want, tc.ok)
			}
		})
	}
}

func target(status models.Status, url string) models.TargetResult {
	r := models.TargetResult{Status: status}
	if url != "" {
		r.URL = &url
	}
	return r
}

func conversion(share *models.ShareInfo, targets ...any) *models.ConvertResponse {
	c := &models.ConvertResponse{
		Source: models.SourceContent{
			Service: "tidal", URL: "https://tidal.com/track/1", Title: "Nightcall", Artists: []string{"Kavinsky"},
		},
		Share: share,
	}
	for i := 0; i+1 < len(targets); i += 2 {
		c.Targets.Set(targets[i].(string), targets[i+1].(models.TargetResult))
	}
	return c
}

func TestEmbed(t *testing.T) {
	share := &models.ShareInfo{ID: "abc", URL: "https://hop.test/c/abc"}
	c := conversion(share,
		"spotify", target(models.StatusOK, "https://open.spotify.com/track/sp1"),
		"deezer", target(models.StatusOKLow, "https://deezer.com/track/9"),
		"qobuz", target(models.StatusNotFound, ""),
		"tidal", target(models.StatusOK, ""),
	)
	c.Source.Artwork = "https://img.test/a.jpg"

	got := canonical(t, discord.Embed(c, name))
	want := canonical(t, map[string]any{
		"title": "Nightcall · Kavinsky",
		"url":   "https://hop.test/c/abc",
		"description": "[Tidal](https://tidal.com/track/1)\n" +
			"[Spotify](https://open.spotify.com/track/sp1)\n" +
			"[Deezer](https://deezer.com/track/9) (~)",
		"color":     0x89B4FA,
		"thumbnail": map[string]any{"url": "https://img.test/a.jpg"},
	})
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Embed = %v\nwant %v", got, want)
	}
}

func TestEmbedWithoutShareArtworkOrArtists(t *testing.T) {
	c := conversion(nil)
	c.Source.Artists = nil
	got := discord.Embed(c, name)
	if got["title"] != "Nightcall" || got["url"] != "https://tidal.com/track/1" {
		t.Fatalf("Embed = %v", got)
	}
	if _, ok := got["thumbnail"]; ok {
		t.Fatalf("empty artwork must not produce a thumbnail: %v", got)
	}

	c.Source.Title = ""
	c.Source.Artists = []string{"Kavinsky", "Lovefoxxx"}
	if title := discord.Embed(c, name)["title"]; title != "Kavinsky, Lovefoxxx" {
		t.Fatalf("title = %q", title)
	}
	c.Source.Artists = nil
	if title := discord.Embed(c, name)["title"]; title != "" {
		t.Fatalf("title = %q, want empty", title)
	}
}

func buttons(t *testing.T, rows []map[string]any) (labels []string) {
	t.Helper()
	for _, row := range rows {
		for _, b := range row["components"].([]map[string]any) {
			labels = append(labels, b["label"].(string))
		}
	}
	return labels
}

func TestComponents(t *testing.T) {
	share := &models.ShareInfo{ID: "abc", URL: "https://hop.test/c/abc"}
	c := conversion(share,
		"spotify", target(models.StatusOK, "https://open.spotify.com/track/sp1"),
		"deezer", target(models.StatusOKLow, "https://deezer.com/track/9"),
		"qobuz", target(models.StatusNotFound, ""),
	)
	rows := discord.Components(c, "Alle Dienste", name)
	want := canonical(t, []map[string]any{{"type": 1, "components": []map[string]any{
		{"type": 2, "style": 5, "label": "Tidal", "url": "https://tidal.com/track/1"},
		{"type": 2, "style": 5, "label": "Spotify", "url": "https://open.spotify.com/track/sp1"},
		{"type": 2, "style": 5, "label": "Deezer (~)", "url": "https://deezer.com/track/9"},
		{"type": 2, "style": 5, "label": "Alle Dienste", "url": "https://hop.test/c/abc"},
	}}})
	if got := canonical(t, rows); !reflect.DeepEqual(got, want) {
		t.Fatalf("Components = %v\nwant %v", got, want)
	}
}

func TestComponentsWithoutShare(t *testing.T) {
	rows := discord.Components(conversion(nil), "Alle Dienste", name)
	if got := buttons(t, rows); !reflect.DeepEqual(got, []string{"Tidal"}) {
		t.Fatalf("labels = %v", got)
	}
}

func TestComponentsSplitIntoRowsOfFiveAndStopAtTwentyFive(t *testing.T) {
	var targets []any
	for i := range 30 {
		id := string(rune('a' + i%26))
		targets = append(targets, id+strings.Repeat("x", i), target(models.StatusOK, "https://t.test/"+id))
	}
	rows := discord.Components(conversion(&models.ShareInfo{URL: "https://hop.test/c/x"}, targets...), "All", func(id string) string { return id })
	if len(rows) != 5 {
		t.Fatalf("rows = %d, want 5", len(rows))
	}
	total := 0
	for _, row := range rows {
		n := len(row["components"].([]map[string]any))
		if n != 5 || row["type"] != 1 {
			t.Fatalf("row = %v", row)
		}
		total += n
	}
	if total != 25 {
		t.Fatalf("buttons = %d, want 25", total)
	}
}

func TestComponentsTruncateTargetLabelsToEightyCharacters(t *testing.T) {
	long := strings.Repeat("ä", 90)
	c := conversion(nil, "deezer", target(models.StatusOKLow, "https://t.test/1"))
	rows := discord.Components(c, "x", func(id string) string {
		if id == "deezer" {
			return long
		}
		return "Tidal-" + strings.Repeat("y", 100)
	})
	got := buttons(t, rows)
	if got[0] != "Tidal-"+strings.Repeat("y", 100) {
		t.Fatalf("source label must not be cut: %q", got[0])
	}
	if want := strings.Repeat("ä", 80); got[1] != want {
		t.Fatalf("target label = %q (%d runes), want 80 runes", got[1], len([]rune(got[1])))
	}
}

func TestPutCommands(t *testing.T) {
	type seen struct {
		method, path, auth, contentType, body string
	}
	var got seen
	status := http.StatusOK
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		got = seen{r.Method, r.URL.Path, r.Header.Get("Authorization"), r.Header.Get("Content-Type"), string(raw)}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"message":"nope"}`)
	}))
	defer ts.Close()

	commands := []map[string]any{{"type": 1, "name": "linkhop"}}
	if err := discord.PutCommands(context.Background(), ts.Client(), ts.URL, "app1", "tok", "", commands); err != nil {
		t.Fatal(err)
	}
	if got.method != http.MethodPut || got.path != "/applications/app1/commands" || got.auth != "Bot tok" || got.contentType != "application/json" {
		t.Fatalf("request = %+v", got)
	}
	if !reflect.DeepEqual(canonical(t, json.RawMessage(got.body)), canonical(t, commands)) {
		t.Fatalf("body = %s", got.body)
	}

	if err := discord.PutCommands(context.Background(), ts.Client(), ts.URL, "app1", "tok", "g9", nil); err != nil {
		t.Fatal(err)
	}
	if got.path != "/applications/app1/guilds/g9/commands" || got.body != "[]" {
		t.Fatalf("guild request = %+v", got)
	}

	status = http.StatusUnauthorized
	err := discord.PutCommands(context.Background(), ts.Client(), ts.URL, "app1", "tok", "", commands)
	if err == nil || !strings.Contains(err.Error(), "401") || !strings.Contains(err.Error(), `{"message":"nope"}`) {
		t.Fatalf("err = %v", err)
	}
}

func TestPutCommandsDefaultsToTheDiscordAPI(t *testing.T) {
	var host string
	client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		host = r.URL.Host + r.URL.Path
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("[]")), Header: http.Header{}}, nil
	})}
	if err := discord.PutCommands(context.Background(), client, "", "app1", "tok", "", nil); err != nil {
		t.Fatal(err)
	}
	if host != "discord.com/api/v10/applications/app1/commands" {
		t.Fatalf("called %q", host)
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
