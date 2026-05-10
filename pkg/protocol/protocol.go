package protocol

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

const Version = "v1"

// NotificationRequest is the stable agent-facing send contract.
// Keep this small: hosts can add delivery features behind named destinations
// without changing what agents need to know.
type NotificationRequest struct {
	To    []string `json:"to,omitempty"`
	Plain string   `json:"plain"`
}

type SendRequest struct {
	Version string              `json:"version,omitempty"`
	Request NotificationRequest `json:"request"`
	Context map[string]string   `json:"context,omitempty"`
}

type Result struct {
	OK     bool      `json:"ok"`
	Sent   []Sent    `json:"sent"`
	Failed []Failure `json:"failed"`
	Error  string    `json:"error,omitempty"`
}

type Sent struct {
	To       string   `json:"to"`
	Provider string   `json:"provider"`
	ID       string   `json:"id,omitempty"`
	Parts    []string `json:"parts,omitempty"`
}

type Failure struct {
	To       string `json:"to,omitempty"`
	Provider string `json:"provider,omitempty"`
	Error    string `json:"error"`
}

type StatusResult struct {
	OK           bool                `json:"ok"`
	Mode         string              `json:"mode,omitempty"`
	Service      string              `json:"service,omitempty"`
	Default      []string            `json:"default,omitempty"`
	Destinations []DestinationStatus `json:"destinations,omitempty"`
	Routes       []RouteStatus       `json:"routes,omitempty"`
	Error        string              `json:"error,omitempty"`
}

type DestinationStatus struct {
	Name     string `json:"name"`
	Provider string `json:"provider,omitempty"`
	Status   string `json:"status,omitempty"`
	Detail   string `json:"detail,omitempty"`
}

type RouteStatus struct {
	Name string   `json:"name"`
	To   []string `json:"to,omitempty"`
}

type ProblemDetails struct {
	Type   string `json:"type,omitempty"`
	Title  string `json:"title,omitempty"`
	Status int    `json:"status,omitempty"`
	Detail string `json:"detail,omitempty"`
}

func DecodeNotificationRequest(raw []byte) (NotificationRequest, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()

	var req NotificationRequest
	if err := decoder.Decode(&req); err != nil {
		return NotificationRequest{}, fmt.Errorf("invalid request JSON: %w", err)
	}
	if err := ensureSingleJSONValue(decoder); err != nil {
		return NotificationRequest{}, err
	}
	if err := req.Validate(); err != nil {
		return NotificationRequest{}, err
	}
	return req, nil
}

func (r NotificationRequest) Validate() error {
	if strings.TrimSpace(r.Plain) == "" {
		return errors.New(`"plain" is required`)
	}
	seen := map[string]struct{}{}
	for _, target := range r.To {
		name := strings.TrimSpace(target)
		if name == "" {
			return errors.New(`"to" cannot contain empty destination names`)
		}
		if _, ok := seen[name]; ok {
			return fmt.Errorf("duplicate destination %q", name)
		}
		seen[name] = struct{}{}
	}
	return nil
}

func NormalizeResult(result Result) Result {
	if result.Sent == nil {
		result.Sent = []Sent{}
	}
	if result.Failed == nil {
		result.Failed = []Failure{}
	}
	return result
}

func ErrorResult(err error) Result {
	message := "send failed"
	if err != nil && strings.TrimSpace(err.Error()) != "" {
		message = strings.TrimSpace(err.Error())
	}
	return Result{
		OK:     false,
		Sent:   []Sent{},
		Failed: []Failure{},
		Error:  message,
	}
}

func ensureSingleJSONValue(decoder *json.Decoder) error {
	var extra any
	err := decoder.Decode(&extra)
	if errors.Is(err, io.EOF) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("invalid trailing JSON: %w", err)
	}
	return errors.New("request JSON must contain exactly one value")
}
