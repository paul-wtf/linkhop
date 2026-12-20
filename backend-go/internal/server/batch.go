package server

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"runtime/debug"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/sync/errgroup"

	"github.com/paul-wtf/linkhop/backend-go/internal/apperr"
	"github.com/paul-wtf/linkhop/backend-go/internal/models"
	"github.com/paul-wtf/linkhop/backend-go/internal/shortlinks"
	"github.com/paul-wtf/linkhop/backend-go/internal/urlparser"
)

const (
	maxBatch         = 20
	batchConcurrency = 4
	maxBatchBody     = 1 << 20
	trailingPunct    = ">).,!?\"'];:"
)

// RE2's \S is ASCII-only; this class is Python's \S, so a non-breaking space ends a URL.
const nonSpace = `[^\x09-\x0d\x1c-\x20\x{85}\p{Z}]`

var tokenRE = regexp.MustCompile(`(?i)(?:https?://` + nonSpace + `+|spotify:[a-z]+:[A-Za-z0-9]+|` +
	`\b(?:isrc:)?[A-Za-z]{2}-?[A-Za-z0-9]{3}-?\d{2}-?\d{5}\b|` +
	`\b(?:upc:|ean:)?\d{12,13}\b)`)

func isRecognized(candidate string) bool {
	if shortlinks.IsShortLink(candidate) {
		return true
	}
	if _, _, ok := urlparser.ParseIdentifier(candidate); ok {
		return true
	}
	_, err := urlparser.Parse(candidate)
	return err == nil
}

func isWordRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r)
}

// RE2's \b only knows ASCII word characters. Python's also treats "é" or "音" beside an identifier as part of a word, so the identifier alternatives get that check here; URLs and spotify: URIs have no \b.
func wordBounded(text string, start, end int) bool {
	token := text[start:end]
	if hasPrefixFold(token, "http://") || hasPrefixFold(token, "https://") || hasPrefixFold(token, "spotify:") {
		return true
	}
	before, _ := utf8.DecodeLastRuneInString(text[:start])
	after, _ := utf8.DecodeRuneInString(text[end:])
	return (start == 0 || !isWordRune(before)) && (end == len(text) || !isWordRune(after))
}

func hasPrefixFold(s, prefix string) bool {
	return len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix)
}

func findTokens(text string) []string {
	var tokens []string
	for pos := 0; pos < len(text); {
		loc := tokenRE.FindStringIndex(text[pos:])
		if loc == nil {
			break
		}
		start, end := pos+loc[0], pos+loc[1]
		if wordBounded(text, start, end) {
			tokens = append(tokens, text[start:end])
			pos = end
			continue
		}
		_, width := utf8.DecodeRuneInString(text[start:])
		pos = start + width
	}
	return tokens
}

func ExtractMusicLinks(text string) []string {
	seen := map[string]bool{}
	var found []string
	for _, token := range findTokens(text) {
		candidate := strings.TrimRight(token, trailingPunct)
		if candidate == "" || seen[candidate] {
			continue
		}
		if isRecognized(candidate) {
			seen[candidate] = true
			found = append(found, candidate)
		}
	}
	return found
}

func (s *Server) batchRoute(w http.ResponseWriter, r *http.Request) error {
	req, err := decodeBatchRequest(w, r)
	if err != nil {
		return err
	}
	urls, truncated, err := batchURLs(req)
	if err != nil {
		return err
	}
	var targets []string
	if len(req.Targets) > 0 {
		targets = splitTargets(strings.Join(req.Targets, ","))
	}

	items := s.convertAll(r, urls, targets, req.Share)
	if err := r.Context().Err(); err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, models.BatchConvertResponse{Items: items, Truncated: truncated})
}

func decodeBatchRequest(w http.ResponseWriter, r *http.Request) (models.BatchConvertRequest, error) {
	var req models.BatchConvertRequest
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBatchBody))
	if err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			return req, invalidParam("body", "request body too large")
		}
		return req, err
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return req, invalidParam("body", "field required")
	}
	if err := models.Unmarshal(body, &req); err != nil {
		return req, invalidParam("body", "input should be a valid JSON object")
	}
	return req, nil
}

func batchURLs(req models.BatchConvertRequest) (urls []string, truncated bool, err error) {
	switch {
	case req.URLs != nil:
		seen := map[string]bool{}
		for _, entry := range req.URLs {
			if cleaned := trimSpaces(entry); cleaned != "" && !seen[cleaned] {
				seen[cleaned] = true
				urls = append(urls, cleaned)
			}
		}
		if len(urls) > maxBatch {
			return nil, false, apperr.New("batch_too_large", http.StatusBadRequest, fmt.Sprintf("batch supports at most %d URLs", maxBatch))
		}
	case req.Text != nil:
		urls = ExtractMusicLinks(*req.Text)
		if len(urls) > maxBatch {
			urls, truncated = urls[:maxBatch], true
		}
	}
	if len(urls) == 0 {
		return nil, false, apperr.New("empty_batch", http.StatusBadRequest, "provide at least one supported music URL or identifier")
	}
	return urls, truncated, nil
}

func (s *Server) convertAll(r *http.Request, urls, targets []string, share bool) []models.BatchConvertItem {
	items := make([]models.BatchConvertItem, len(urls))
	var group errgroup.Group
	group.SetLimit(batchConcurrency)
	for i, rawURL := range urls {
		group.Go(func() error {
			items[i] = s.convertItem(r, rawURL, targets, share)
			return nil
		})
	}
	_ = group.Wait()
	return items
}

// A panic here would end the process: net/http only recovers panics on the handler goroutine.
func (s *Server) convertItem(r *http.Request, rawURL string, targets []string, share bool) (item models.BatchConvertItem) {
	ctx := r.Context()
	defer func() {
		if p := recover(); p != nil {
			s.Logger.ErrorContext(ctx, "batch conversion panicked", "url", rawURL, "panic", p, "stack", string(debug.Stack()))
			item = errorItem(rawURL, models.ErrorBody{Code: "server_error", Message: fmt.Sprintf("unexpected: %v", p)})
		}
	}()
	if err := ctx.Err(); err != nil {
		return classifiedItem(rawURL, err)
	}
	resp, err := s.convert(ctx, r, rawURL, targets, share)
	if err != nil {
		return classifiedItem(rawURL, err)
	}
	return models.BatchConvertItem{URL: rawURL, Status: models.ConversionStatusOK, Result: resp}
}

func classifiedItem(rawURL string, err error) models.BatchConvertItem {
	_, body, _ := apperr.Classify(err)
	return errorItem(rawURL, body)
}

func errorItem(rawURL string, body models.ErrorBody) models.BatchConvertItem {
	return models.BatchConvertItem{URL: rawURL, Status: models.ConversionStatusError, Error: &body}
}
