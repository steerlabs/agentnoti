package backend

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/steerlabs/agentnoti/pkg/protocol"
)

const (
	defaultRemoteTimeout = 15 * time.Second
	maxRemoteBodyBytes   = 1 << 20
)

type RemoteOptions struct {
	BaseURL     string
	Token       string
	ContextJSON string
	TimeoutMS   int
	HTTPClient  *http.Client
}

type Remote struct {
	baseURL string
	token   string
	context map[string]string
	client  *http.Client
}

func NewRemote(options RemoteOptions) (*Remote, error) {
	baseURL, err := normalizeRemoteURL(options.BaseURL)
	if err != nil {
		return nil, err
	}
	token := strings.TrimSpace(options.Token)
	if token == "" {
		return nil, errors.New("remote mode requires AGENTNOTI_TOKEN")
	}
	context, err := decodeContext(options.ContextJSON)
	if err != nil {
		return nil, err
	}
	client := options.HTTPClient
	if client == nil {
		timeout := defaultRemoteTimeout
		if options.TimeoutMS > 0 {
			timeout = time.Duration(options.TimeoutMS) * time.Millisecond
		}
		client = &http.Client{Timeout: timeout}
	}
	return &Remote{
		baseURL: baseURL,
		token:   token,
		context: context,
		client:  client,
	}, nil
}

func (r *Remote) Send(ctx context.Context, req protocol.NotificationRequest) protocol.Result {
	if err := req.Validate(); err != nil {
		return protocol.ErrorResult(err)
	}
	var result protocol.Result
	if err := r.doJSON(ctx, http.MethodPost, "/v1/send", protocol.SendRequest{
		Version: protocol.Version,
		Request: req,
		Context: r.context,
	}, &result); err != nil {
		return protocol.ErrorResult(err)
	}
	return protocol.NormalizeResult(result)
}

func (r *Remote) Status(ctx context.Context) (protocol.StatusResult, error) {
	var status protocol.StatusResult
	if err := r.doJSON(ctx, http.MethodGet, "/v1/status", nil, &status); err != nil {
		return protocol.StatusResult{}, err
	}
	return status, nil
}

func (r *Remote) BaseURL() string {
	return r.baseURL
}

func (r *Remote) doJSON(ctx context.Context, method, path string, body any, out any) error {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}
	request, err := http.NewRequestWithContext(ctx, method, r.baseURL+path, reader)
	if err != nil {
		return err
	}
	request.Header.Set("accept", "application/json, application/problem+json")
	request.Header.Set("authorization", "Bearer "+r.token)
	request.Header.Set("user-agent", "agentnoti/"+protocol.Version)
	if body != nil {
		request.Header.Set("content-type", "application/json")
	}

	response, err := r.client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(response.Body, maxRemoteBodyBytes+1))
	if err != nil {
		return err
	}
	if len(raw) > maxRemoteBodyBytes {
		return fmt.Errorf("remote response exceeded %d bytes", maxRemoteBodyBytes)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return remoteHTTPError(response, raw)
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return errors.New("remote response was empty")
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("decode remote response: %w", err)
	}
	return nil
}

func normalizeRemoteURL(value string) (string, error) {
	value = strings.TrimRight(strings.TrimSpace(value), "/")
	if value == "" {
		return "", errors.New("remote mode requires AGENTNOTI_REMOTE_URL")
	}
	parsed, err := url.Parse(value)
	if err != nil {
		return "", err
	}
	if parsed.Scheme != "https" && parsed.Scheme != "http" {
		return "", errors.New("AGENTNOTI_REMOTE_URL must use http or https")
	}
	if parsed.Scheme == "http" && !isLoopbackHost(parsed.Hostname()) {
		return "", errors.New("AGENTNOTI_REMOTE_URL must use https unless the host is localhost or loopback")
	}
	if parsed.Host == "" {
		return "", errors.New("AGENTNOTI_REMOTE_URL must include a host")
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", errors.New("AGENTNOTI_REMOTE_URL must not include a query string or fragment")
	}
	return parsed.String(), nil
}

func isLoopbackHost(host string) bool {
	switch strings.ToLower(strings.TrimSpace(host)) {
	case "localhost", "127.0.0.1", "::1":
		return true
	default:
		return false
	}
}

func decodeContext(value string) (map[string]string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, nil
	}
	var context map[string]string
	if err := json.Unmarshal([]byte(value), &context); err != nil {
		return nil, fmt.Errorf("AGENTNOTI_CONTEXT_JSON must be a JSON object with string values: %w", err)
	}
	if len(context) == 0 {
		return nil, nil
	}
	out := make(map[string]string, len(context))
	for key, item := range context {
		key = strings.TrimSpace(key)
		if key == "" {
			return nil, errors.New("AGENTNOTI_CONTEXT_JSON cannot contain empty keys")
		}
		out[key] = item
	}
	return out, nil
}

func remoteHTTPError(response *http.Response, raw []byte) error {
	message := strings.TrimSpace(string(raw))
	if strings.Contains(strings.ToLower(response.Header.Get("content-type")), "application/problem+json") {
		var problem protocol.ProblemDetails
		if err := json.Unmarshal(raw, &problem); err == nil {
			switch {
			case strings.TrimSpace(problem.Detail) != "":
				message = strings.TrimSpace(problem.Detail)
			case strings.TrimSpace(problem.Title) != "":
				message = strings.TrimSpace(problem.Title)
			}
		}
	} else {
		var payload struct {
			Error   string `json:"error"`
			Message string `json:"message"`
		}
		if err := json.Unmarshal(raw, &payload); err == nil {
			switch {
			case strings.TrimSpace(payload.Error) != "":
				message = strings.TrimSpace(payload.Error)
			case strings.TrimSpace(payload.Message) != "":
				message = strings.TrimSpace(payload.Message)
			}
		}
	}
	if message == "" {
		message = response.Status
	}
	return fmt.Errorf("remote request failed (%d): %s", response.StatusCode, message)
}
