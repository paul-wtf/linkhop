package discord

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/paul-wtf/linkhop/backend-go/internal/models"
)

const APIBase = "https://discord.com/api/v10"

const (
	TypePing               = 1
	TypeApplicationCommand = 2
	ResponsePong           = 1
	ResponseDeferred       = 5
	CommandMessage         = 3
)

const (
	accent       = 0x89B4FA
	maxButtons   = 25
	rowWidth     = 5
	maxLabelLen  = 80
	maxErrorBody = 64 << 10
)

// Go's \S is ASCII-only; Python's also stops at U+001C to U+001F, U+0085 and the Unicode space separators.
const pythonSpace = `\t-\r\x1c-\x20\x{85}\x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}`

var linkPattern = regexp.MustCompile(`(?:https?://|spotify:)[^` + pythonSpace + `]+`)

const trailingPunct = ">).,!?\"'"

var texts = map[string]map[string]string{
	"de": {
		"no_link":      "In dieser Nachricht steht kein Musik-Link.",
		"unsupported":  "linkhop kennt diesen Link nicht.",
		"not_found":    "Zu diesem Link wurde nichts gefunden.",
		"failed":       "Die Konvertierung ist fehlgeschlagen.",
		"share_button": "Alle Dienste",
	},
	"en": {
		"no_link":      "There is no music link in this message.",
		"unsupported":  "linkhop does not know this link.",
		"not_found":    "Nothing was found for this link.",
		"failed":       "The conversion failed.",
		"share_button": "All services",
	},
}

func Texts(locale string) map[string]string {
	if strings.HasPrefix(locale, "de") {
		return texts["de"]
	}
	return texts["en"]
}

func everywhere(command map[string]any) map[string]any {
	command["integration_types"] = []int{0, 1}
	command["contexts"] = []int{0, 1, 2}
	return command
}

var Commands = []map[string]any{
	everywhere(map[string]any{
		"type":        1,
		"name":        "linkhop",
		"description": "Find a music link or search query on the other streaming services",
		"description_localizations": map[string]string{
			"de": "Einen Musik-Link oder Suchbegriff bei den anderen Diensten finden",
		},
		"options": []map[string]any{{
			"type": 3, "name": "link", "required": true,
			"description": "Music link, ISRC/UPC, or search query",
			"description_localizations": map[string]string{
				"de": "Musik-Link, ISRC/UPC oder Suchbegriff",
			},
		}},
	}),
	everywhere(map[string]any{"type": CommandMessage, "name": "linkhop"}),
}

func Verify(publicKeyHex, signatureHex, timestamp string, body []byte) bool {
	key, err := hex.DecodeString(publicKeyHex)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return false
	}
	signature, err := hex.DecodeString(signatureHex)
	if err != nil || len(signature) != ed25519.SignatureSize {
		return false
	}
	return ed25519.Verify(key, append([]byte(timestamp), body...), signature)
}

func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func IsMessageCommand(data map[string]any) bool {
	kind, _ := data["type"].(float64)
	return kind == CommandMessage
}

func LinkOf(data map[string]any, isMusicLink func(string) bool) (string, bool) {
	if IsMessageCommand(data) {
		target, _ := data["target_id"].(string)
		content, _ := asMap(asMap(asMap(data["resolved"])["messages"])[target])["content"].(string)
		for _, found := range linkPattern.FindAllString(content, -1) {
			if candidate := strings.TrimRight(found, trailingPunct); isMusicLink(candidate) {
				return candidate, true
			}
		}
		return "", false
	}
	options, _ := data["options"].([]any)
	if len(options) == 0 {
		return "", false
	}
	value, ok := asMap(options[0])["value"].(string)
	return value, ok
}

func available(c *models.ConvertResponse, id string) (models.TargetResult, bool) {
	t, _ := c.Targets.Get(id)
	return t, (t.Status == models.StatusOK || t.Status == models.StatusOKLow) && t.URL != nil && *t.URL != ""
}

func Embed(c *models.ConvertResponse, serviceName func(string) string) map[string]any {
	source := c.Source
	lines := []string{fmt.Sprintf("[%s](%s)", serviceName(source.Service), source.URL)}
	for id := range c.Targets.All() {
		t, ok := available(c, id)
		if !ok {
			continue
		}
		hint := ""
		if t.Status == models.StatusOKLow {
			hint = " (~)"
		}
		lines = append(lines, fmt.Sprintf("[%s](%s)%s", serviceName(id), *t.URL, hint))
	}

	var titleParts []string
	for _, part := range []string{source.Title, strings.Join(source.Artists, ", ")} {
		if part != "" {
			titleParts = append(titleParts, part)
		}
	}
	link := source.URL
	if c.Share != nil {
		link = c.Share.URL
	}
	embed := map[string]any{
		"title":       strings.Join(titleParts, " · "),
		"url":         link,
		"description": strings.Join(lines, "\n"),
		"color":       accent,
	}
	if source.Artwork != "" {
		embed["thumbnail"] = map[string]any{"url": source.Artwork}
	}
	return embed
}

func button(label, url string) map[string]any {
	return map[string]any{"type": 2, "style": 5, "label": label, "url": url}
}

func Components(c *models.ConvertResponse, shareLabel string, serviceName func(string) string) []map[string]any {
	buttons := []map[string]any{button(serviceName(c.Source.Service), c.Source.URL)}
	for id := range c.Targets.All() {
		t, ok := available(c, id)
		if !ok {
			continue
		}
		label := serviceName(id)
		if t.Status == models.StatusOKLow {
			label += " (~)"
		}
		if runes := []rune(label); len(runes) > maxLabelLen {
			label = string(runes[:maxLabelLen])
		}
		buttons = append(buttons, button(label, *t.URL))
	}
	if c.Share != nil {
		buttons = append(buttons, button(shareLabel, c.Share.URL))
	}
	buttons = buttons[:min(len(buttons), maxButtons)]

	var rows []map[string]any
	for row := range sliceChunks(buttons, rowWidth) {
		rows = append(rows, map[string]any{"type": 1, "components": row})
	}
	return rows
}

func sliceChunks[T any](s []T, n int) func(yield func([]T) bool) {
	return func(yield func([]T) bool) {
		for len(s) > 0 {
			k := min(n, len(s))
			if !yield(s[:k:k]) {
				return
			}
			s = s[k:]
		}
	}
}

func PutCommands(ctx context.Context, client *http.Client, apiBase, appID, token, guildID string, commands []map[string]any) error {
	if apiBase == "" {
		apiBase = APIBase
	}
	endpoint := apiBase + "/applications/" + url.PathEscape(appID)
	if guildID != "" {
		endpoint += "/guilds/" + url.PathEscape(guildID)
	}
	body, err := models.Marshal(commands)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, endpoint+"/commands", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bot "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= http.StatusBadRequest {
		refusal, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
		return fmt.Errorf("discord refused: %d %s", resp.StatusCode, refusal)
	}
	return nil
}
