package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/steerlabs/agentnoti/internal/config"
)

const discordWebhookTextLimit = 2000

type DiscordWebhook struct{}

func (DiscordWebhook) ID() string { return "discord.webhook" }

func (p DiscordWebhook) Validate(destination config.Destination) error {
	if strings.TrimSpace(destination.URL) != "" {
		return nil
	}
	if strings.TrimSpace(destination.WebhookID) != "" && strings.TrimSpace(destination.WebhookToken) != "" {
		return nil
	}
	return fmt.Errorf("%s destination %q requires url or webhook_id/webhook_token", p.ID(), destination.Name)
}

func (p DiscordWebhook) Send(ctx context.Context, destination config.Destination, plain string) (Receipt, error) {
	ctx, cancel := context.WithTimeout(ctx, timeoutFor(destination))
	defer cancel()

	endpoint, err := discordWebhookURL(destination)
	if err != nil {
		return Receipt{}, err
	}

	var ids []string
	for _, chunk := range chunkText(plain, discordWebhookTextLimit) {
		raw, err := postJSON(ctx, endpoint, nil, map[string]any{
			"content": chunk,
			"allowed_mentions": map[string]any{
				"parse": []string{},
			},
		})
		if err != nil {
			return Receipt{}, err
		}
		var response struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(raw, &response); err == nil && strings.TrimSpace(response.ID) != "" {
			ids = append(ids, response.ID)
		}
	}
	return Receipt{Provider: p.ID(), IDs: ids}, nil
}

func discordWebhookURL(destination config.Destination) (string, error) {
	raw := strings.TrimSpace(destination.URL)
	if raw == "" {
		raw = "https://discord.com/api/v10/webhooks/" + url.PathEscape(strings.TrimSpace(destination.WebhookID)) + "/" + url.PathEscape(strings.TrimSpace(destination.WebhookToken))
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	query := parsed.Query()
	if query.Get("wait") == "" {
		query.Set("wait", "true")
	}
	parsed.RawQuery = query.Encode()
	return parsed.String(), nil
}
