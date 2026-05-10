package backend

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
)

const (
	EnvMode        = "AGENTNOTI_MODE"
	EnvRemoteURL   = "AGENTNOTI_REMOTE_URL"
	EnvToken       = "AGENTNOTI_TOKEN"
	EnvContextJSON = "AGENTNOTI_CONTEXT_JSON"
	EnvTimeoutMS   = "AGENTNOTI_TIMEOUT_MS"
)

type Mode string

const (
	ModeAuto   Mode = "auto"
	ModeLocal  Mode = "local"
	ModeRemote Mode = "remote"
)

type Options struct {
	Mode        string
	ConfigPath  string
	RemoteURL   string
	Token       string
	ContextJSON string
	TimeoutMS   int
	HTTPClient  *http.Client
}

type Selection struct {
	Mode   Mode
	Local  *Local
	Remote *Remote
}

func Select(options Options) (Selection, error) {
	options = options.withEnvDefaults()
	mode, err := normalizeMode(options.Mode)
	if err != nil {
		return Selection{}, err
	}
	if mode == ModeAuto {
		hasRemoteURL := strings.TrimSpace(options.RemoteURL) != ""
		hasToken := strings.TrimSpace(options.Token) != ""
		switch {
		case hasRemoteURL && hasToken:
			mode = ModeRemote
		case hasRemoteURL != hasToken:
			return Selection{}, errors.New("remote mode requires both AGENTNOTI_REMOTE_URL and AGENTNOTI_TOKEN")
		default:
			mode = ModeLocal
		}
	}

	switch mode {
	case ModeLocal:
		return Selection{Mode: ModeLocal, Local: &Local{ConfigPath: options.ConfigPath}}, nil
	case ModeRemote:
		remote, err := NewRemote(RemoteOptions{
			BaseURL:     options.RemoteURL,
			Token:       options.Token,
			ContextJSON: options.ContextJSON,
			TimeoutMS:   options.TimeoutMS,
			HTTPClient:  options.HTTPClient,
		})
		if err != nil {
			return Selection{}, err
		}
		return Selection{Mode: ModeRemote, Remote: remote}, nil
	default:
		return Selection{}, fmt.Errorf("unsupported agentnoti mode %q", mode)
	}
}

func (o Options) withEnvDefaults() Options {
	if strings.TrimSpace(o.Mode) == "" {
		o.Mode = os.Getenv(EnvMode)
	}
	if strings.TrimSpace(o.RemoteURL) == "" {
		o.RemoteURL = os.Getenv(EnvRemoteURL)
	}
	if strings.TrimSpace(o.Token) == "" {
		o.Token = os.Getenv(EnvToken)
	}
	if strings.TrimSpace(o.ContextJSON) == "" {
		o.ContextJSON = os.Getenv(EnvContextJSON)
	}
	if o.TimeoutMS <= 0 {
		o.TimeoutMS = parsePositiveInt(os.Getenv(EnvTimeoutMS))
	}
	return o
}

func normalizeMode(value string) (Mode, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "auto":
		return ModeAuto, nil
	case "local":
		return ModeLocal, nil
	case "remote", "cloud":
		return ModeRemote, nil
	default:
		return "", fmt.Errorf("AGENTNOTI_MODE must be auto, local, remote, or cloud")
	}
}

func parsePositiveInt(value string) int {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}
	var out int
	for _, r := range value {
		if r < '0' || r > '9' {
			return 0
		}
		out = out*10 + int(r-'0')
	}
	return out
}
