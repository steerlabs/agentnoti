package core

import (
	"context"
	"testing"

	"github.com/steerlabs/agentnoti/internal/config"
	"github.com/steerlabs/agentnoti/internal/providers"
	"github.com/steerlabs/agentnoti/internal/schema"
)

type fakeProvider struct {
	id      string
	fail    bool
	echoURL bool
}

func (p fakeProvider) ID() string { return p.id }

func (p fakeProvider) Validate(config.Destination) error { return nil }

func (p fakeProvider) Send(context.Context, config.Destination, string) (providers.Receipt, error) {
	if p.fail {
		return providers.Receipt{}, errFake
	}
	if p.echoURL {
		return providers.Receipt{}, fakeError("Post https://secret.example/hook: token secret-token")
	}
	return providers.Receipt{Provider: p.id, IDs: []string{"id-1"}}, nil
}

type fakeError string

func (e fakeError) Error() string { return string(e) }

const errFake = fakeError("boom")

func TestSendSuccess(t *testing.T) {
	cfg := config.File{
		Default: []string{"work"},
		Destinations: []config.Destination{{
			Name:     "work",
			Provider: "fake",
		}},
	}
	sender := NewSender(cfg, providers.NewRegistry(fakeProvider{id: "fake"}))
	result := sender.Send(context.Background(), schema.NotificationRequest{Plain: "hello"})
	if !result.OK || len(result.Sent) != 1 || result.Sent[0].ID != "id-1" {
		t.Fatalf("unexpected result: %#v", result)
	}
}

func TestSendFailure(t *testing.T) {
	cfg := config.File{
		Default: []string{"work"},
		Destinations: []config.Destination{{
			Name:     "work",
			Provider: "fake",
		}},
	}
	sender := NewSender(cfg, providers.NewRegistry(fakeProvider{id: "fake", fail: true}))
	result := sender.Send(context.Background(), schema.NotificationRequest{Plain: "hello"})
	if result.OK || len(result.Failed) != 1 {
		t.Fatalf("unexpected result: %#v", result)
	}
}

func TestSendRedactsDestinationSecrets(t *testing.T) {
	cfg := config.File{
		Default: []string{"work"},
		Destinations: []config.Destination{{
			Name:         "work",
			Provider:     "fake",
			URL:          "https://secret.example/hook",
			WebhookToken: "secret-token",
		}},
	}
	sender := NewSender(cfg, providers.NewRegistry(fakeProvider{id: "fake", echoURL: true}))
	result := sender.Send(context.Background(), schema.NotificationRequest{Plain: "hello"})
	if result.OK || len(result.Failed) != 1 {
		t.Fatalf("unexpected result: %#v", result)
	}
	if result.Failed[0].Error != "Post [redacted-url]: token [redacted-token]" {
		t.Fatalf("error = %q", result.Failed[0].Error)
	}
}
