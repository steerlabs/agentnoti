package providers

import (
	"context"

	"github.com/steerlabs/agentnoti/internal/config"
)

const slackWebhookTextLimit = 8000

type SlackWebhook struct{}

func (SlackWebhook) ID() string { return "slack.webhook" }

func (p SlackWebhook) Validate(destination config.Destination) error {
	return validateURLField(p.ID(), destination)
}

func (p SlackWebhook) Send(ctx context.Context, destination config.Destination, plain string) (Receipt, error) {
	ctx, cancel := context.WithTimeout(ctx, timeoutFor(destination))
	defer cancel()

	for _, chunk := range chunkText(plain, slackWebhookTextLimit) {
		if _, err := postJSON(ctx, destination.URL, nil, map[string]string{"text": chunk}); err != nil {
			return Receipt{}, err
		}
	}
	return Receipt{Provider: p.ID()}, nil
}
