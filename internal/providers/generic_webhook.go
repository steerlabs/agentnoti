package providers

import (
	"context"
	"fmt"
	"strings"

	"github.com/steerlabs/agentnoti/internal/config"
)

const genericWebhookTextLimit = 8000

type GenericWebhook struct{}

func (GenericWebhook) ID() string { return "webhook" }

func (p GenericWebhook) Validate(destination config.Destination) error {
	if err := validateURLField(p.ID(), destination); err != nil {
		return err
	}
	method := strings.ToUpper(strings.TrimSpace(destination.Method))
	if method != "" && method != "POST" {
		return fmt.Errorf("%s destination %q only supports POST right now", p.ID(), destination.Name)
	}
	return nil
}

func (p GenericWebhook) Send(ctx context.Context, destination config.Destination, plain string) (Receipt, error) {
	ctx, cancel := context.WithTimeout(ctx, timeoutFor(destination))
	defer cancel()

	headers := map[string]string{}
	for key, value := range destination.Headers {
		headers[key] = value
	}

	for _, chunk := range chunkText(plain, genericWebhookTextLimit) {
		if _, err := postJSON(ctx, destination.URL, headers, map[string]string{"plain": chunk}); err != nil {
			return Receipt{}, err
		}
	}
	return Receipt{Provider: p.ID()}, nil
}
