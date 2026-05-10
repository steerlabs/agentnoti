package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/steerlabs/agentnoti/internal/config"
)

const telegramTextLimit = 4096

type Telegram struct{}

func (Telegram) ID() string { return "telegram" }

func (p Telegram) Validate(destination config.Destination) error {
	if strings.TrimSpace(destination.BotToken) == "" {
		return fmt.Errorf("%s destination %q requires bot_token", p.ID(), destination.Name)
	}
	if strings.TrimSpace(destination.ChatID) == "" {
		return fmt.Errorf("%s destination %q requires chat_id", p.ID(), destination.Name)
	}
	return nil
}

func (p Telegram) Send(ctx context.Context, destination config.Destination, plain string) (Receipt, error) {
	ctx, cancel := context.WithTimeout(ctx, timeoutFor(destination))
	defer cancel()

	endpoint, err := telegramSendMessageURL(destination)
	if err != nil {
		return Receipt{}, err
	}

	var ids []string
	for _, chunk := range chunkText(plain, telegramTextLimit) {
		raw, err := postJSON(ctx, endpoint, nil, map[string]any{
			"chat_id": destination.ChatID,
			"text":    chunk,
		})
		if err != nil {
			return Receipt{}, err
		}
		var response struct {
			OK          bool   `json:"ok"`
			Description string `json:"description"`
			Result      struct {
				MessageID int `json:"message_id"`
			} `json:"result"`
		}
		if err := json.Unmarshal(raw, &response); err != nil {
			return Receipt{}, err
		}
		if !response.OK {
			if strings.TrimSpace(response.Description) != "" {
				return Receipt{}, fmt.Errorf("telegram: %s", response.Description)
			}
			return Receipt{}, fmt.Errorf("telegram send failed")
		}
		if response.Result.MessageID > 0 {
			ids = append(ids, fmt.Sprintf("%d", response.Result.MessageID))
		}
	}
	return Receipt{Provider: p.ID(), IDs: ids}, nil
}

func telegramSendMessageURL(destination config.Destination) (string, error) {
	base := strings.TrimRight(strings.TrimSpace(destination.APIURL), "/")
	if base == "" {
		base = "https://api.telegram.org"
	}
	parsed, err := url.Parse(base + "/bot" + destination.BotToken + "/sendMessage")
	if err != nil {
		return "", err
	}
	return parsed.String(), nil
}
