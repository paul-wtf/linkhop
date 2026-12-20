package server

import (
	"io"
	"net/http"
	"strings"

	"github.com/paul-wtf/linkhop/backend-go/internal/models"
)

var serviceNames = map[string]string{
	"spotify":       "Spotify",
	"deezer":        "Deezer",
	"tidal":         "Tidal",
	"youtube_music": "YouTube Music",
	"apple_music":   "Apple Music",
	"bandcamp":      "Bandcamp",
	"soundcloud":    "SoundCloud",
	"qobuz":         "Qobuz",
}

var KnownServices = func() map[string]bool {
	known := make(map[string]bool, len(serviceNames))
	for id := range serviceNames {
		known[id] = true
	}
	return known
}()

func ServiceName(id string) string {
	if name, ok := serviceNames[id]; ok {
		return name
	}
	return id
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) error {
	redisOK := s.Cache.Ping(r.Context())
	postgresOK := s.PingDB(r.Context()) == nil
	resp := models.HealthResponse{Status: models.HealthStatusOK, Redis: redisOK, Postgres: postgresOK}
	status := http.StatusOK
	if !redisOK || !postgresOK {
		resp.Status = models.HealthStatusDegraded
		status = http.StatusServiceUnavailable
	}
	return writeJSON(w, status, resp)
}

func (s *Server) services(w http.ResponseWriter, _ *http.Request) error {
	resp := models.ServicesResponse{Services: []models.ServiceInfo{}}
	for _, id := range s.Adapters.IDs() {
		a, _ := s.Adapters.Get(id)
		caps := a.Capabilities()
		info := models.ServiceInfo{ID: id, Name: ServiceName(id), Capabilities: []models.ContentType{}}
		for _, c := range []struct {
			ok bool
			t  models.ContentType
		}{{caps.Track, models.ContentTypeTrack}, {caps.Album, models.ContentTypeAlbum}, {caps.Artist, models.ContentTypeArtist}} {
			if c.ok {
				info.Capabilities = append(info.Capabilities, c.t)
			}
		}
		resp.Services = append(resp.Services, info)
	}
	return writeJSON(w, http.StatusOK, resp)
}

func (s *Server) metrics(w http.ResponseWriter, _ *http.Request) error {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	_, _ = io.WriteString(w, s.Metrics.Render())
	return nil
}

const openSearchTemplate = `<?xml version="1.0" encoding="UTF-8"?>
<OpenSearchDescription xmlns="http://a9.com/-/spec/opensearch/1.1/">
  <ShortName>linkhop</ShortName>
  <Description>Musik-Links zwischen Streaming-Diensten konvertieren</Description>
  <InputEncoding>UTF-8</InputEncoding>
  <Url type="text/html" template=%s/>
</OpenSearchDescription>
`

func (s *Server) openSearch(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Content-Type", "application/opensearchdescription+xml")
	body := strings.Replace(openSearchTemplate, "%s", quoteAttr(requestOrigin(r)+"/?q={searchTerms}"), 1)
	_, _ = io.WriteString(w, body)
	return nil
}

var attrEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\n", "&#10;", "\r", "&#13;", "\t", "&#9;")

// quoteAttr is Python's xml.sax.saxutils.quoteattr.
func quoteAttr(v string) string {
	v = attrEscaper.Replace(v)
	if !strings.Contains(v, `"`) {
		return `"` + v + `"`
	}
	if !strings.Contains(v, "'") {
		return "'" + v + "'"
	}
	return `"` + strings.ReplaceAll(v, `"`, "&quot;") + `"`
}

func (s *Server) openAPI(w http.ResponseWriter, _ *http.Request) error {
	spec, err := s.spec()
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(spec)
	return nil
}
