package core

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/steerlabs/agentnoti/internal/config"
	"github.com/steerlabs/agentnoti/internal/providers"
	"github.com/steerlabs/agentnoti/pkg/protocol"
)

const DefaultConcurrency = 4

type Sender struct {
	Config      config.File
	Registry    providers.Registry
	Concurrency int
}

type Result = protocol.Result
type Sent = protocol.Sent
type Failure = protocol.Failure

func NewSender(cfg config.File, registry providers.Registry) Sender {
	return Sender{Config: cfg, Registry: registry, Concurrency: DefaultConcurrency}
}

func (s Sender) Send(ctx context.Context, req protocol.NotificationRequest) Result {
	result := Result{
		OK:     true,
		Sent:   []Sent{},
		Failed: []Failure{},
	}

	destinations, err := s.Config.ResolveTargets(req.To)
	if err != nil {
		result.OK = false
		result.Error = err.Error()
		return result
	}

	concurrency := s.Concurrency
	if concurrency <= 0 {
		concurrency = DefaultConcurrency
	}
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	sentByIndex := make([]*Sent, len(destinations))
	failureByIndex := make([]*Failure, len(destinations))

	for index, destination := range destinations {
		index := index
		destination := destination
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			sent, failure := s.sendOne(ctx, destination, req.Plain)
			if failure != nil {
				failureByIndex[index] = failure
				return
			}
			sentByIndex[index] = sent
		}()
	}
	wg.Wait()
	for _, sent := range sentByIndex {
		if sent != nil {
			result.Sent = append(result.Sent, *sent)
		}
	}
	for _, failure := range failureByIndex {
		if failure != nil {
			result.OK = false
			result.Failed = append(result.Failed, *failure)
		}
	}
	return result
}

func (s Sender) sendOne(ctx context.Context, destination config.Destination, plain string) (*Sent, *Failure) {
	provider, err := s.Registry.Get(destination.Provider)
	if err != nil {
		return nil, &Failure{To: destination.Name, Provider: destination.Provider, Error: err.Error()}
	}
	if err := provider.Validate(destination); err != nil {
		return nil, &Failure{To: destination.Name, Provider: provider.ID(), Error: err.Error()}
	}
	receipt, err := provider.Send(ctx, destination, plain)
	if err != nil {
		return nil, &Failure{To: destination.Name, Provider: provider.ID(), Error: sanitizeError(err, destination)}
	}
	sent := Sent{To: destination.Name, Provider: provider.ID()}
	if len(receipt.IDs) == 1 {
		sent.ID = receipt.IDs[0]
	} else if len(receipt.IDs) > 1 {
		sent.Parts = receipt.IDs
	}
	return &sent, nil
}

func sanitizeError(err error, destination config.Destination) string {
	if err == nil {
		return ""
	}
	message := strings.TrimSpace(err.Error())
	if message == "" {
		return "send failed"
	}
	message = redact(message, destination)
	if len(message) > 500 {
		return fmt.Sprintf("%s...", message[:500])
	}
	return message
}

func redact(message string, destination config.Destination) string {
	replacements := map[string]string{
		destination.URL:          "[redacted-url]",
		destination.BotToken:     "[redacted-token]",
		destination.WebhookToken: "[redacted-token]",
		destination.Password:     "[redacted-password]",
	}
	for _, value := range destination.Headers {
		replacements[value] = "[redacted-header]"
	}
	for secret, replacement := range replacements {
		secret = strings.TrimSpace(secret)
		if len(secret) >= 6 {
			message = strings.ReplaceAll(message, secret, replacement)
		}
	}
	return message
}
