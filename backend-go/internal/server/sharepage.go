package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/sync/singleflight"

	"github.com/paul-wtf/linkhop/backend-go/internal/apperr"
	"github.com/paul-wtf/linkhop/backend-go/internal/db"
	"github.com/paul-wtf/linkhop/backend-go/internal/models"
	"github.com/paul-wtf/linkhop/backend-go/internal/ogimage"
)

const (
	shellTTL       = 60 * time.Second
	shellBackoff   = 5 * time.Second
	maxShellLength = 4 << 20
)

var ogTypes = map[models.ContentType]string{
	models.ContentTypeTrack:  "music.song",
	models.ContentTypeAlbum:  "music.album",
	models.ContentTypeArtist: "profile",
}

var sharePathRE = regexp.MustCompile(`^/c/([A-Za-z0-9_-]+)/?$`)

// Python's html.escape(quote=True) writes &quot; and &#x27;, where html.EscapeString writes &#34; and &#39;.
var htmlEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#x27;")

type shellCache struct {
	mu       sync.Mutex
	html     string
	have     bool
	fetched  time.Time
	failedAt time.Time
	group    singleflight.Group
	now      func() time.Time
}

func (c *shellCache) clock() time.Time {
	if c.now != nil {
		return c.now()
	}
	return time.Now()
}

// settled reports whether no fetch is due: the shell is fresh, or a refresh failed a moment ago.
func (c *shellCache) settled() (html string, have, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.clock()
	fresh := c.have && now.Sub(c.fetched) < shellTTL
	backingOff := !c.failedAt.IsZero() && now.Sub(c.failedAt) < shellBackoff
	return c.html, c.have, fresh || backingOff
}

// A failed refresh serves the previous shell, which still boots the app; with no shell at all the caller falls back to a bare page.
func (c *shellCache) get(ctx context.Context, fetch func(context.Context) (string, error)) (string, bool) {
	if html, have, ok := c.settled(); ok {
		return html, have
	}
	_, _, _ = c.group.Do("shell", func() (any, error) {
		if _, _, ok := c.settled(); ok {
			return nil, nil
		}
		html, err := fetch(context.WithoutCancel(ctx))
		c.mu.Lock()
		defer c.mu.Unlock()
		if err != nil {
			c.failedAt = c.clock()
			return nil, err
		}
		c.html, c.have, c.fetched, c.failedAt = html, true, c.clock(), time.Time{}
		return nil, nil
	})
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.html, c.have
}

func (s *Server) fetchShell(ctx context.Context) (string, error) {
	base := strings.TrimRight(s.Settings.FrontendURL, "/")
	if base == "" {
		return "", errors.New("frontend url is not configured")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/index.html", nil)
	if err != nil {
		return "", err
	}
	resp, err := s.HTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return "", fmt.Errorf("frontend answered %s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxShellLength+1))
	if err != nil {
		return "", err
	}
	if len(body) > maxShellLength {
		return "", fmt.Errorf("frontend shell is larger than %d bytes", maxShellLength)
	}
	return string(body), nil
}

func (s *Server) frontendShell(ctx context.Context) (string, bool) {
	return s.shell.get(ctx, s.fetchShell)
}

func writeHTML(w http.ResponseWriter, status int, body string) error {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, err := io.WriteString(w, body)
	return err
}

func shareNotFound(shortID string) error {
	return apperr.New("share_not_found", http.StatusNotFound, "short id not found: "+shortID)
}

func (s *Server) peekShare(ctx context.Context, shortID string) (db.Conversion, error) {
	row, err := s.Shares.PeekConversion(ctx, shortID)
	if errors.Is(err, pgx.ErrNoRows) {
		return db.Conversion{}, shareNotFound(shortID)
	}
	return row, err
}

func previewTitle(src models.SourceContent) string {
	parts := make([]string, 0, 2)
	if src.Title != "" {
		parts = append(parts, src.Title)
	}
	if artists := strings.Join(src.Artists, ", "); artists != "" {
		parts = append(parts, artists)
	}
	return strings.Join(parts, " · ")
}

func availableServices(resp *models.ConvertResponse) []string {
	services := []string{resp.Source.Service}
	for id, target := range resp.Targets.All() {
		if target.Status == models.StatusOK || target.Status == models.StatusOKLow {
			services = append(services, id)
		}
	}
	return services
}

func displayNames(ids []string) []string {
	names := make([]string, len(ids))
	for i, id := range ids {
		names[i] = ServiceName(id)
	}
	return names
}

// quote is Python's urllib.parse.quote(v, safe="").
func quote(v string) string {
	return strings.ReplaceAll(url.QueryEscape(v), "+", "%20")
}

func previewTags(resp *models.ConvertResponse, pageURL, baseURL, shortID string) (title, tags string) {
	rawTitle := previewTitle(resp.Source)
	oembedURL := baseURL + "/api/v1/oembed?url=" + quote(pageURL) + "&format=json"
	properties := [][2]string{
		{"og:site_name", "linkhop"},
		{"og:type", ogTypes[resp.Source.ContentType]},
		{"og:title", rawTitle},
		{"og:description", strings.Join(displayNames(availableServices(resp)), " · ")},
		{"og:url", pageURL},
		{"og:image", baseURL + "/c/" + shortID + "/og.png"},
		{"og:image:width", "1200"},
		{"og:image:height", "630"},
	}
	var b strings.Builder
	for _, p := range properties {
		fmt.Fprintf(&b, `<meta property="%s" content="%s" />`, p[0], htmlEscaper.Replace(p[1]))
	}
	b.WriteString(`<meta name="twitter:card" content="summary_large_image" />`)
	fmt.Fprintf(&b, `<link rel="alternate" type="application/json+oembed" href="%s" title="%s" />`,
		htmlEscaper.Replace(oembedURL), htmlEscaper.Replace(rawTitle))
	return htmlEscaper.Replace(rawTitle), b.String()
}

func fallbackPage(tags, title, sourceURL string) string {
	target := htmlEscaper.Replace("/?url=" + quote(sourceURL))
	return `<!doctype html><html><head><meta charset="utf-8" />` +
		"<title>" + title + " · linkhop</title>" + tags +
		`<meta http-equiv="refresh" content="0; url=` + target + `" /></head>` +
		`<body><a href="` + target + `">linkhop</a></body></html>`
}

func (s *Server) sharePage(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	shortID := pathValue(r, "short_id")
	shell, haveShell := s.frontendShell(ctx)

	row, err := s.Shares.PeekConversion(ctx, shortID)
	if errors.Is(err, pgx.ErrNoRows) {
		return writeHTML(w, http.StatusNotFound, shell)
	}
	if err != nil {
		return err
	}

	resp, err := s.convert(ctx, r, row.SourceURL, nil, false)
	if err != nil {
		s.Logger.DebugContext(ctx, "share preview skipped", "short_id", shortID, "error", err)
		if haveShell {
			return writeHTML(w, http.StatusOK, shell)
		}
		return writeHTML(w, http.StatusOK, fallbackPage("", "linkhop", row.SourceURL))
	}

	baseURL := requestOrigin(r)
	title, tags := previewTags(resp, baseURL+"/c/"+shortID, baseURL, shortID)
	if !haveShell {
		return writeHTML(w, http.StatusOK, fallbackPage(tags, title, row.SourceURL))
	}
	page := strings.Replace(shell, "<title>linkhop</title>", "<title>"+title+" · linkhop</title>", 1)
	return writeHTML(w, http.StatusOK, strings.Replace(page, "</head>", tags+"</head>", 1))
}

func (s *Server) shareOGImage(w http.ResponseWriter, r *http.Request) error {
	row, err := s.peekShare(r.Context(), pathValue(r, "short_id"))
	if err != nil {
		return err
	}
	resp, err := s.convert(r.Context(), r, row.SourceURL, nil, false)
	if err != nil {
		return err
	}
	card := ogimage.Render(resp.Source.Title, strings.Join(resp.Source.Artists, ", "), displayNames(availableServices(resp)))
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	_, _ = w.Write(card)
	return nil
}

type oembedResponse struct {
	Version         string `json:"version"`
	Type            string `json:"type"`
	Title           string `json:"title"`
	AuthorName      string `json:"author_name"`
	ProviderName    string `json:"provider_name"`
	ProviderURL     string `json:"provider_url"`
	ThumbnailURL    string `json:"thumbnail_url"`
	ThumbnailWidth  int    `json:"thumbnail_width"`
	ThumbnailHeight int    `json:"thumbnail_height"`
}

func (s *Server) oembed(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	rawURL, err := requiredString(q, "url", 0, 0)
	if err != nil {
		return err
	}
	format := "json"
	if v, ok := lastValue(q, "format"); ok {
		format = v
	}
	if strings.ToLower(format) != "json" {
		return apperr.New("unsupported_format", http.StatusNotImplemented, "only json oEmbed is supported")
	}
	shortID, ok := sharePathID(rawURL)
	if !ok {
		return apperr.New("invalid_url", http.StatusBadRequest, "expected a /c/<id> share URL")
	}
	row, err := s.peekShare(r.Context(), shortID)
	if err != nil {
		return err
	}
	resp, err := s.convert(r.Context(), r, row.SourceURL, nil, false)
	if err != nil {
		return err
	}
	baseURL := requestOrigin(r)
	return writeJSON(w, http.StatusOK, oembedResponse{
		Version:         "1.0",
		Type:            "link",
		Title:           previewTitle(resp.Source),
		AuthorName:      strings.Join(resp.Source.Artists, ", "),
		ProviderName:    "linkhop",
		ProviderURL:     baseURL,
		ThumbnailURL:    baseURL + "/c/" + shortID + "/og.png",
		ThumbnailWidth:  1200,
		ThumbnailHeight: 630,
	})
}

var paramSchemes = map[string]bool{
	"": true, "ftp": true, "hdl": true, "prospero": true, "http": true, "imap": true, "https": true,
	"shttp": true, "rtsp": true, "rtspu": true, "sip": true, "sips": true, "mms": true, "sftp": true, "tel": true,
}

var urlWhitespaceStripper = strings.NewReplacer("\t", "", "\r", "", "\n", "")

// sharePathID reads the path the way Python's urlparse does, which accepts inputs net/url rejects, such as a space in the host.
func sharePathID(raw string) (string, bool) {
	raw = strings.TrimLeftFunc(urlWhitespaceStripper.Replace(raw), func(r rune) bool { return r <= ' ' })
	scheme := ""
	if i := strings.IndexByte(raw, ':'); i > 0 && isASCIILetter(raw[0]) && strings.IndexFunc(raw[:i], notSchemeChar) < 0 {
		scheme, raw = strings.ToLower(raw[:i]), raw[i+1:]
	}
	if strings.HasPrefix(raw, "//") {
		if end := strings.IndexAny(raw[2:], "/?#"); end >= 0 {
			raw = raw[2+end:]
		} else {
			raw = ""
		}
	}
	if i := strings.IndexAny(raw, "#?"); i >= 0 {
		raw = raw[:i]
	}
	if paramSchemes[scheme] {
		from := max(strings.LastIndexByte(raw, '/'), 0)
		if i := strings.IndexByte(raw[from:], ';'); i >= 0 {
			raw = raw[:from+i]
		}
	}
	m := sharePathRE.FindStringSubmatch(raw)
	if m == nil {
		return "", false
	}
	return m[1], true
}

func isASCIILetter(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func notSchemeChar(r rune) bool {
	switch {
	case r >= 0x80:
		return true
	case isASCIILetter(byte(r)), r >= '0' && r <= '9', r == '+', r == '-', r == '.':
		return false
	}
	return true
}
