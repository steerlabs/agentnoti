package backend

import (
	"context"

	"github.com/steerlabs/agentnoti/internal/config"
	"github.com/steerlabs/agentnoti/internal/core"
	"github.com/steerlabs/agentnoti/internal/providers"
	"github.com/steerlabs/agentnoti/pkg/protocol"
)

type Local struct {
	ConfigPath string
	Registry   providers.Registry
}

func (l Local) Send(ctx context.Context, req protocol.NotificationRequest) protocol.Result {
	if err := req.Validate(); err != nil {
		return protocol.ErrorResult(err)
	}
	cfg, _, err := config.Load(l.ConfigPath)
	if err != nil {
		return protocol.ErrorResult(err)
	}
	registry := l.Registry
	if len(registry.IDs()) == 0 {
		registry = providers.DefaultRegistry()
	}
	return protocol.NormalizeResult(core.NewSender(cfg, registry).Send(ctx, req))
}
