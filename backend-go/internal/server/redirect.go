package server

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/paul-wtf/linkhop/backend-go/internal/apperr"
	"github.com/paul-wtf/linkhop/backend-go/internal/db"
	"github.com/paul-wtf/linkhop/backend-go/internal/models"
)

// Starlette quotes the Location header with this safe set on top of the unreserved characters.
const locationSafe = "_.-~:/%#?=@[]!$&'()*+,;"

func locationValue(dest string) string {
	var b strings.Builder
	for i := 0; i < len(dest); i++ {
		c := dest[i]
		if isASCIILetter(c) || c >= '0' && c <= '9' || strings.IndexByte(locationSafe, c) >= 0 {
			b.WriteByte(c)
			continue
		}
		fmt.Fprintf(&b, "%%%02X", c)
	}
	return b.String()
}

func redirect(w http.ResponseWriter, dest string) error {
	w.Header().Set("Location", locationValue(dest))
	w.WriteHeader(http.StatusFound)
	return nil
}

func (s *Server) checkService(service string) error {
	if _, ok := s.Adapters.Get(service); ok || KnownServices[service] {
		return nil
	}
	return apperr.New("unknown_service", http.StatusNotFound, "unknown service: "+service)
}

func targetURLFor(resp *models.ConvertResponse, service string) (string, bool) {
	if resp.Source.Service == service {
		return resp.Source.URL, true
	}
	target, ok := resp.Targets.Get(service)
	if ok && (target.Status == models.StatusOK || target.Status == models.StatusOKLow) && target.URL != nil && *target.URL != "" {
		return *target.URL, true
	}
	return "", false
}

func (s *Server) goRoute(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	q := r.URL.Query()
	rawURL, _ := lastValue(q, "url")
	m, err := metadataParams(q)
	if err != nil {
		return err
	}
	service := pathValue(r, "service")
	if err := s.checkService(service); err != nil {
		return err
	}

	sourceURL := rawURL
	switch {
	case rawURL != "":
	case m.title != nil || m.artist != nil:
		if sourceURL, err = s.resolveQuery(ctx, m); err != nil {
			return err
		}
	default:
		return apperr.New("invalid_query", http.StatusBadRequest, "url or title/artist is required")
	}

	resp, err := s.convert(ctx, r, sourceURL, nil, false)
	if err != nil {
		return err
	}
	if dest, ok := targetURLFor(resp, service); ok {
		return redirect(w, dest)
	}
	id, err := s.Shares.GetOrCreateShortID(ctx, db.ConversionSource{
		Service: resp.Source.Service,
		Type:    string(resp.Source.ContentType),
		ID:      resp.Source.ID,
		URL:     resp.Source.URL,
	})
	if err != nil {
		return err
	}
	return redirect(w, "/c/"+id)
}

func (s *Server) shareServiceRoute(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	shortID, service := pathValue(r, "short_id"), pathValue(r, "service")
	if err := s.checkService(service); err != nil {
		return err
	}
	row, err := s.Shares.LookupConversion(ctx, shortID)
	if errors.Is(err, pgx.ErrNoRows) {
		return shareNotFound(shortID)
	}
	if err != nil {
		return err
	}
	resp, err := s.convert(ctx, r, row.SourceURL, nil, false)
	if err != nil {
		return err
	}
	if dest, ok := targetURLFor(resp, service); ok {
		return redirect(w, dest)
	}
	return redirect(w, "/c/"+row.ShortID)
}

func (s *Server) matchRedirect(w http.ResponseWriter, r *http.Request) error {
	m, err := metadataParams(r.URL.Query())
	if err != nil {
		return err
	}
	var resp *models.ConvertResponse
	sourceURL, err := s.resolveQuery(r.Context(), m)
	if err == nil {
		resp, err = s.convert(r.Context(), r, sourceURL, nil, true)
	}
	if _, notFound := errors.AsType[*apperr.NotFoundError](err); notFound {
		var parts []string
		for _, part := range []*string{m.artist, m.title} {
			if part != nil && trimSpaces(*part) != "" {
				parts = append(parts, trimSpaces(*part))
			}
		}
		if len(parts) == 0 {
			return redirect(w, "/")
		}
		return redirect(w, "/?"+url.Values{"q": {strings.Join(parts, " ")}}.Encode())
	}
	if err != nil {
		return err
	}
	if resp.Share != nil {
		return redirect(w, "/c/"+resp.Share.ID)
	}
	return redirect(w, "/?"+url.Values{"url": {resp.Source.URL}}.Encode())
}
