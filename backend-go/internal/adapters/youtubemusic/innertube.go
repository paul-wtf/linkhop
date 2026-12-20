package youtubemusic

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"

	"github.com/paul-wtf/linkhop/backend-go/internal/adapters"
)

const (
	apiPath   = "/youtubei/v1/"
	userAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:88.0) Gecko/20100101 Firefox/88.0"
)

// InnerTube has no call that maps an audio playlist to its album; the playlist page embeds the album's MPRE browse ID.
var albumBrowseIDPattern = regexp.MustCompile(`MPRE[A-Za-z0-9_-]+`)

func (a *Adapter) clientContext() map[string]any {
	return map[string]any{
		"client": map[string]any{
			"clientName": "WEB_REMIX",
			// Any version of this shape is accepted; deriving it from the date, as ytmusicapi does, keeps it from going stale.
			"clientVersion": "1." + a.now().UTC().Format("20060102") + ".01.00",
			"hl":            "en",
		},
		"user": map[string]any{},
	}
}

// The player answers UNPLAYABLE ("The page needs to be reloaded") unless this is roughly today's day number.
func (a *Adapter) signatureTimestamp() int64 {
	return a.now().Unix()/86400 - 1
}

func (a *Adapter) setHeaders(req *http.Request) {
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Origin", webBase)
	// Declines the EU cookie consent; without it, EU clients are redirected to consent.youtube.com.
	req.Header.Set("Cookie", "SOCS=CAI")
}

func (a *Adapter) post(ctx context.Context, endpoint string, body map[string]any) (map[string]any, error) {
	body["context"] = a.clientContext()
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	call := "POST " + apiPath + endpoint
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.baseURL+apiPath+endpoint+"?alt=json&prettyPrint=false", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	a.setHeaders(req)
	req.Header.Set("Content-Type", "application/json")

	raw, err := a.do(ctx, req, call)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		a.log.WarnContext(ctx, "undecodable response", "request", call, "body", string(raw[:min(len(raw), 500)]))
		return nil, &adapters.AdapterError{Service: serviceID, Message: call + ": invalid JSON"}
	}
	return out, nil
}

func (a *Adapter) albumBrowseID(ctx context.Context, playlistID string) (string, error) {
	call := "GET /playlist"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.baseURL+"/playlist?list="+url.QueryEscape(playlistID), nil)
	if err != nil {
		return "", err
	}
	a.setHeaders(req)

	page, err := a.do(ctx, req, call)
	if err != nil {
		return "", err
	}
	return string(albumBrowseIDPattern.Find(page)), nil
}

func (a *Adapter) do(ctx context.Context, req *http.Request, call string) ([]byte, error) {
	resp, err := a.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s: %s: %w", serviceID, call, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 500))
		a.log.WarnContext(ctx, "request failed", "request", call, "status_code", resp.StatusCode, "body", string(body))
		return nil, &adapters.AdapterError{Service: serviceID, Message: call + ": " + strconv.Itoa(resp.StatusCode)}
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("%s: read %s: %w", serviceID, call, err)
	}
	return body, nil
}

func nav(v any, path ...any) any {
	for _, step := range path {
		switch key := step.(type) {
		case string:
			m, ok := v.(map[string]any)
			if !ok {
				return nil
			}
			v = m[key]
		case int:
			s, ok := v.([]any)
			if !ok || key < 0 || key >= len(s) {
				return nil
			}
			v = s[key]
		}
	}
	return v
}

func navString(v any, path ...any) string {
	s, _ := nav(v, path...).(string)
	return s
}

func navList(v any, path ...any) []any {
	l, _ := nav(v, path...).([]any)
	return l
}

func widestThumbnail(thumbnails []any) string {
	best, bestWidth := "", -1.0
	for _, t := range thumbnails {
		width, _ := nav(t, "width").(float64)
		if width > bestWidth {
			best, bestWidth = navString(t, "url"), width
		}
	}
	return best
}

func secondsToMS(seconds string) *int {
	n, err := strconv.Atoi(seconds)
	if err != nil {
		return nil
	}
	return new(n * 1000)
}
