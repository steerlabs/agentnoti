package providers

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/steerlabs/agentnoti/internal/config"
)

const DefaultTimeout = 15 * time.Second

type Receipt struct {
	Provider string
	IDs      []string
}

type Provider interface {
	ID() string
	Validate(destination config.Destination) error
	Send(ctx context.Context, destination config.Destination, plain string) (Receipt, error)
}

type Registry struct {
	providers map[string]Provider
}

func DefaultRegistry() Registry {
	return NewRegistry(
		SlackWebhook{},
		DiscordWebhook{},
		Telegram{},
		EmailSMTP{},
		IMessageIMSG{},
		MacOSNotification{},
		GenericWebhook{},
	)
}

func NewRegistry(items ...Provider) Registry {
	providers := make(map[string]Provider, len(items))
	for _, provider := range items {
		providers[provider.ID()] = provider
	}
	return Registry{providers: providers}
}

func (r Registry) Get(id string) (Provider, error) {
	normalized := strings.TrimSpace(id)
	if normalized == "" {
		return nil, errors.New("provider is required")
	}
	provider, ok := r.providers[normalized]
	if !ok {
		return nil, fmt.Errorf("unknown provider %q (available: %s)", normalized, strings.Join(r.IDs(), ", "))
	}
	return provider, nil
}

func (r Registry) IDs() []string {
	ids := make([]string, 0, len(r.providers))
	for id := range r.providers {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

func timeoutFor(destination config.Destination) time.Duration {
	if destination.TimeoutMS <= 0 {
		return DefaultTimeout
	}
	return time.Duration(destination.TimeoutMS) * time.Millisecond
}

func validateURLField(providerID string, destination config.Destination) error {
	if strings.TrimSpace(destination.URL) == "" {
		return fmt.Errorf("%s destination %q requires url", providerID, destination.Name)
	}
	return nil
}
