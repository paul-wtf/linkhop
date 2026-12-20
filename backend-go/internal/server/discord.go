package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"runtime/debug"
	"strings"
	"time"

	"github.com/paul-wtf/linkhop/backend-go/internal/adapters"
	"github.com/paul-wtf/linkhop/backend-go/internal/apperr"
	"github.com/paul-wtf/linkhop/backend-go/internal/discord"
	"github.com/paul-wtf/linkhop/backend-go/internal/models"
	"github.com/paul-wtf/linkhop/backend-go/internal/shortlinks"
	"github.com/paul-wtf/linkhop/backend-go/internal/urlparser"
)

const (
	maxInteractionBody = 1 << 20
	// Discord's interaction token stays valid for 15 minutes.
	followUpTimeout = 5 * time.Minute
)

type interaction struct {
	Type          int            `json:"type"`
	ApplicationID string         `json:"application_id"`
	Token         string         `json:"token"`
	Locale        string         `json:"locale"`
	Data          map[string]any `json:"data"`
}

func unsupportedInteraction() error {
	return apperr.New("unsupported_interaction", http.StatusBadRequest, "unsupported interaction")
}

func (s *Server) discordInteractions(w http.ResponseWriter, r *http.Request) error {
	publicKey := s.Settings.DiscordPublicKey
	if publicKey == "" {
		return apperr.New("not_found", http.StatusNotFound, "discord commands are not enabled")
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxInteractionBody))
	if err != nil {
		return err
	}
	if !discord.Verify(publicKey, r.Header.Get("X-Signature-Ed25519"), r.Header.Get("X-Signature-Timestamp"), body) {
		return apperr.New("invalid_signature", http.StatusUnauthorized, "invalid request signature")
	}

	var in interaction
	if err := models.Unmarshal(body, &in); err != nil {
		return unsupportedInteraction()
	}
	switch in.Type {
	case discord.TypePing:
		return writeJSON(w, http.StatusOK, map[string]int{"type": discord.ResponsePong})
	case discord.TypeApplicationCommand:
		s.startFollowUp(r, in)
		return writeJSON(w, http.StatusOK, map[string]int{"type": discord.ResponseDeferred})
	}
	return unsupportedInteraction()
}

// Discord wants an answer within three seconds and a fresh conversion can take longer, so the answer is edited in afterwards.
func (s *Server) startFollowUp(r *http.Request, in interaction) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), followUpTimeout)
	detached := r.Clone(ctx)
	s.wg.Go(func() {
		defer cancel()
		defer func() {
			if v := recover(); v != nil {
				s.logPanic(ctx, "discord follow-up", v)
			}
		}()
		s.answerInteraction(ctx, detached, in)
	})
}

func (s *Server) logPanic(ctx context.Context, what string, v any) {
	s.Logger.ErrorContext(ctx, "panic", "where", what, "panic", fmt.Sprint(v), "stack", string(debug.Stack()))
}

func (s *Server) answerInteraction(ctx context.Context, r *http.Request, in interaction) {
	command := "slash"
	if discord.IsMessageCommand(in.Data) {
		command = "message"
	}
	message, status := s.discordMessage(ctx, r, in)
	s.Metrics.ObserveDiscord(command, status)
	if err := s.patchOriginal(ctx, in, message); err != nil {
		s.Logger.ErrorContext(ctx, "discord follow-up failed", "error", err)
	}
}

func (s *Server) discordMessage(ctx context.Context, r *http.Request, in interaction) (message map[string]any, status string) {
	texts := discord.Texts(in.Locale)
	defer func() {
		if v := recover(); v != nil {
			s.logPanic(ctx, "discord conversion", v)
			message, status = map[string]any{"content": texts["failed"]}, "error"
		}
	}()

	raw, _ := discord.LinkOf(in.Data, isMusicLink)
	value := trimSpaces(raw)
	if value == "" {
		return map[string]any{"content": texts["no_link"]}, "no_link"
	}
	conversion, err := s.convertForDiscord(ctx, r, value)
	switch {
	case err == nil:
		return map[string]any{
			"embeds":     []map[string]any{discord.Embed(conversion, ServiceName)},
			"components": discord.Components(conversion, texts["share_button"], ServiceName),
		}, "ok"
	case errors.Is(err, urlparser.ErrUnsupportedURL):
		return map[string]any{"content": texts["unsupported"]}, "unsupported"
	case isNotFound(err):
		return map[string]any{"content": texts["not_found"]}, "not_found"
	}
	s.Logger.ErrorContext(ctx, "discord conversion failed", "error", err)
	return map[string]any{"content": texts["failed"]}, "error"
}

func isNotFound(err error) bool {
	_, ok := errors.AsType[*apperr.NotFoundError](err)
	return ok
}

func (s *Server) convertForDiscord(ctx context.Context, r *http.Request, value string) (*models.ConvertResponse, error) {
	target := value
	if !looksLikeURL(value) && !isMusicLink(value) {
		var err error
		if target, err = s.firstSearchHit(ctx, value); err != nil {
			return nil, err
		}
	}
	return s.convert(ctx, r, target, nil, true)
}

func looksLikeURL(text string) bool {
	return strings.HasPrefix(text, "http://") || strings.HasPrefix(text, "https://") || strings.HasPrefix(text, "spotify:")
}

func isMusicLink(raw string) bool {
	if shortlinks.IsShortLink(raw) {
		return true
	}
	if _, _, ok := urlparser.ParseIdentifier(raw); ok {
		return true
	}
	_, err := urlparser.Parse(raw)
	return err == nil
}

func (s *Server) firstSearchHit(ctx context.Context, query string) (string, error) {
	for _, id := range searchableServices {
		adapter, ok := s.Adapters.Get(id)
		if !ok {
			continue
		}
		searcher, ok := adapter.(adapters.TextSearcher)
		if !ok {
			continue
		}
		hits, err := searcher.TextSearch(ctx, query)
		if err != nil {
			return "", err
		}
		if len(hits) > 0 {
			return hits[0].URL, nil
		}
	}
	return "", apperr.SourceNotFound("no search match for query: %s", query)
}

func (s *Server) patchOriginal(ctx context.Context, in interaction, message map[string]any) error {
	body, err := models.Marshal(message)
	if err != nil {
		return err
	}
	base := s.DiscordAPI
	if base == "" {
		base = discord.APIBase
	}
	endpoint := base + "/webhooks/" + url.PathEscape(in.ApplicationID) + "/" + url.PathEscape(in.Token) + "/messages/@original"
	req, err := http.NewRequestWithContext(ctx, http.MethodPatch, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("discord answered %s", resp.Status)
	}
	return nil
}
