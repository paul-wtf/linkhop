package server

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/paul-wtf/linkhop/backend-go/internal/apperr"
	"github.com/paul-wtf/linkhop/backend-go/internal/models"
)

// Python's str.split and str.strip also treat U+001C to U+001F as whitespace; unicode.IsSpace does not.
func isSpace(r rune) bool {
	return unicode.IsSpace(r) || r >= 0x1c && r <= 0x1f
}

func collapseSpaces(s string) string {
	return strings.Join(strings.FieldsFunc(s, isSpace), " ")
}

func trimSpaces(s string) string {
	return strings.TrimFunc(s, isSpace)
}

func invalidParam(name, reason string) error {
	return apperr.New("invalid_request", http.StatusUnprocessableEntity, name+": "+reason)
}

// Starlette decodes the query string and the path with errors="replace".
func validUTF8(s string) string {
	return strings.ToValidUTF8(s, string(utf8.RuneError))
}

// lastValue follows Starlette, which keeps the last of repeated query parameters.
func lastValue(q url.Values, name string) (string, bool) {
	values, ok := q[name]
	if !ok || len(values) == 0 {
		return "", false
	}
	return validUTF8(values[len(values)-1]), true
}

func pathValue(r *http.Request, name string) string {
	return validUTF8(r.PathValue(name))
}

type metadataQuery struct {
	contentType          models.ContentType
	title, artist, album *string
}

func metadataParams(q url.Values) (metadataQuery, error) {
	contentType, err := enum(q, "type", "track", "track", "album", "artist")
	if err != nil {
		return metadataQuery{}, err
	}
	title, err := optionalString(q, "title", 1, 200)
	if err != nil {
		return metadataQuery{}, err
	}
	artist, err := optionalString(q, "artist", 1, 200)
	if err != nil {
		return metadataQuery{}, err
	}
	album, err := optionalString(q, "album", 0, 200)
	if err != nil {
		return metadataQuery{}, err
	}
	return metadataQuery{models.ContentType(contentType), title, artist, album}, nil
}

func (s *Server) resolveQuery(ctx context.Context, m metadataQuery) (string, error) {
	return s.resolveMetadataURL(ctx, m.contentType, m.title, m.artist, m.album)
}

func characters(n int) string {
	if n == 1 {
		return "1 character"
	}
	return strconv.Itoa(n) + " characters"
}

func checkLength(name, v string, minLen, maxLen int) error {
	n := utf8.RuneCountInString(v)
	if n < minLen {
		return invalidParam(name, "string should have at least "+characters(minLen))
	}
	if maxLen > 0 && n > maxLen {
		return invalidParam(name, "string should have at most "+characters(maxLen))
	}
	return nil
}

// requiredString and optionalString count characters as pydantic does; maxLen 0 means unbounded.
func requiredString(q url.Values, name string, minLen, maxLen int) (string, error) {
	v, ok := lastValue(q, name)
	if !ok {
		return "", invalidParam(name, "field required")
	}
	if err := checkLength(name, v, minLen, maxLen); err != nil {
		return "", err
	}
	return v, nil
}

func optionalString(q url.Values, name string, minLen, maxLen int) (*string, error) {
	v, ok := lastValue(q, name)
	if !ok {
		return nil, nil
	}
	if err := checkLength(name, v, minLen, maxLen); err != nil {
		return nil, err
	}
	return &v, nil
}

func enum(q url.Values, name, def string, allowed ...string) (string, error) {
	v, ok := lastValue(q, name)
	if !ok {
		return def, nil
	}
	if slices.Contains(allowed, v) {
		return v, nil
	}
	quoted := make([]string, len(allowed))
	for i, a := range allowed {
		quoted[i] = "'" + a + "'"
	}
	choices := quoted[len(quoted)-1]
	if len(quoted) > 1 {
		choices = strings.Join(quoted[:len(quoted)-1], ", ") + " or " + choices
	}
	return "", invalidParam(name, "input should be "+choices)
}

func intRange(q url.Values, name string, def, minVal, maxVal int) (int, error) {
	v, ok := lastValue(q, name)
	if !ok {
		return def, nil
	}
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		return 0, invalidParam(name, "input should be a valid integer")
	}
	if n < minVal {
		return 0, invalidParam(name, fmt.Sprintf("input should be greater than or equal to %d", minVal))
	}
	if n > maxVal {
		return 0, invalidParam(name, fmt.Sprintf("input should be less than or equal to %d", maxVal))
	}
	return n, nil
}

// boolParam accepts pydantic's strings for bool, a superset of 1/true/on/yes and 0/false/off/no.
func boolParam(q url.Values, name string) (bool, error) {
	v, ok := lastValue(q, name)
	if !ok {
		return false, nil
	}
	switch strings.ToLower(v) {
	case "1", "true", "on", "yes", "t", "y":
		return true, nil
	case "0", "false", "off", "no", "f", "n":
		return false, nil
	}
	return false, invalidParam(name, "input should be a valid boolean")
}
