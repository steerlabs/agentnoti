package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/steerlabs/agentnoti/internal/config"
)

func TestRunSendJSON(t *testing.T) {
	var got struct {
		Text string `json:"text"`
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()

	configPath := filepath.Join(t.TempDir(), "agentnoti.toml")
	err := os.WriteFile(configPath, []byte(`
default = ["work"]

[[destinations]]
name = "work"
provider = "slack.webhook"
url = "`+server.URL+`"
`), 0600)
	if err != nil {
		t.Fatal(err)
	}

	var stdout bytes.Buffer
	code := Run(context.Background(), []string{"send", "--config", configPath, "--json", `{"plain":"hello"}`}, bytes.NewReader(nil), &stdout, &bytes.Buffer{})
	if code != 0 {
		t.Fatalf("code = %d stdout = %s", code, stdout.String())
	}
	if got.Text != "hello" {
		t.Fatalf("got text = %q", got.Text)
	}
	var result struct {
		OK bool `json:"ok"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if !result.OK {
		t.Fatalf("result = %s", stdout.String())
	}
}

func TestRunSendRemoteAutoMode(t *testing.T) {
	var got struct {
		Version string `json:"version"`
		Request struct {
			To    []string `json:"to"`
			Plain string   `json:"plain"`
		} `json:"request"`
		Context map[string]string `json:"context"`
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/send" {
			t.Fatalf("path = %s", r.URL.Path)
		}
		if r.Header.Get("authorization") != "Bearer test-token" {
			t.Fatalf("authorization = %q", r.Header.Get("authorization"))
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"sent":[{"to":"work","provider":"slack.app","id":"msg-1"}],"failed":[]}`))
	}))
	defer server.Close()

	t.Setenv("AGENTNOTI_REMOTE_URL", server.URL)
	t.Setenv("AGENTNOTI_TOKEN", "test-token")
	t.Setenv("AGENTNOTI_CONTEXT_JSON", `{"agent_id":"agent-1","run_id":"run-1"}`)

	var stdout bytes.Buffer
	code := Run(context.Background(), []string{"send", "--plain", "hello", "--to", "work"}, bytes.NewReader(nil), &stdout, &bytes.Buffer{})
	if code != 0 {
		t.Fatalf("code = %d stdout = %s", code, stdout.String())
	}
	if got.Version != "v1" || got.Request.Plain != "hello" || got.Request.To[0] != "work" {
		t.Fatalf("unexpected remote request: %#v", got)
	}
	if got.Context["agent_id"] != "agent-1" || got.Context["run_id"] != "run-1" {
		t.Fatalf("context = %#v", got.Context)
	}
	var result struct {
		OK   bool `json:"ok"`
		Sent []struct {
			Provider string `json:"provider"`
			ID       string `json:"id"`
		} `json:"sent"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if !result.OK || len(result.Sent) != 1 || result.Sent[0].Provider != "slack.app" || result.Sent[0].ID != "msg-1" {
		t.Fatalf("result = %#v", result)
	}
}

func TestRunSendRemoteProblemDetails(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/problem+json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"title":"Unauthorized","detail":"token expired","status":401}`))
	}))
	defer server.Close()

	var stdout bytes.Buffer
	code := Run(context.Background(), []string{
		"send",
		"--mode", "remote",
		"--remote-url", server.URL,
		"--token", "test-token",
		"--plain", "hello",
	}, bytes.NewReader(nil), &stdout, &bytes.Buffer{})
	if code == 0 {
		t.Fatalf("expected non-zero code; stdout = %s", stdout.String())
	}
	var result struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.OK || !strings.Contains(result.Error, "token expired") {
		t.Fatalf("result = %#v", result)
	}
}

func TestRunStatusRemote(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/status" {
			t.Fatalf("path = %s", r.URL.Path)
		}
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{
			"ok": true,
			"service": "test-cloud",
			"default": ["work"],
			"destinations": [{"name":"work","provider":"slack.app","status":"ok"}],
			"routes": [{"name":"urgent","to":["work"]}]
		}`))
	}))
	defer server.Close()

	var stdout, stderr bytes.Buffer
	code := Run(context.Background(), []string{
		"status",
		"--mode", "cloud",
		"--remote-url", server.URL,
		"--token", "test-token",
	}, bytes.NewReader(nil), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("code = %d stdout = %s stderr = %s", code, stdout.String(), stderr.String())
	}
	output := stdout.String()
	for _, want := range []string{"Remote: " + server.URL + " (test-cloud)", "Default: work", "- work (slack.app): ok", "- urgent -> work"} {
		if !strings.Contains(output, want) {
			t.Fatalf("status output missing %q:\n%s", want, output)
		}
	}
}

func TestRunRemoteModeRequiresURLAndToken(t *testing.T) {
	t.Setenv("AGENTNOTI_REMOTE_URL", "https://example.test/agentnoti")
	var stdout bytes.Buffer
	code := Run(context.Background(), []string{"send", "--plain", "hello"}, bytes.NewReader(nil), &stdout, &bytes.Buffer{})
	if code == 0 {
		t.Fatalf("expected non-zero code; stdout = %s", stdout.String())
	}
	var result struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result.Error, "requires both") {
		t.Fatalf("error = %q", result.Error)
	}
}

func TestRunRejectsTitle(t *testing.T) {
	var stdout bytes.Buffer
	code := Run(context.Background(), []string{"send", "--json", `{"plain":"hello","title":"nope"}`}, bytes.NewReader(nil), &stdout, &bytes.Buffer{})
	if code == 0 {
		t.Fatalf("expected non-zero code; stdout = %s", stdout.String())
	}
	var result struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.OK || result.Error == "" {
		t.Fatalf("result = %#v", result)
	}
}

func TestRunRejectsExtraPositionals(t *testing.T) {
	var stdout bytes.Buffer
	code := Run(context.Background(), []string{"send", `{"plain":"hello"}`, "extra"}, bytes.NewReader(nil), &stdout, &bytes.Buffer{})
	if code == 0 {
		t.Fatalf("expected non-zero code; stdout = %s", stdout.String())
	}
}

func TestConfigPath(t *testing.T) {
	var stdout bytes.Buffer
	code := Run(context.Background(), []string{"config", "path"}, bytes.NewReader(nil), &stdout, &bytes.Buffer{})
	if code != 0 {
		t.Fatalf("code = %d stdout = %s", code, stdout.String())
	}
	var result struct {
		OK          bool     `json:"ok"`
		Path        string   `json:"path"`
		SearchPaths []string `json:"search_paths"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if !result.OK || result.Path == "" || len(result.SearchPaths) == 0 {
		t.Fatalf("result = %#v", result)
	}
}

func TestRunSetupEmailWritesConfig(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.toml")
	input := strings.Join([]string{
		"",                  // destination name
		"",                  // custom preset
		"127.0.0.1",         // host
		"2525",              // port
		"agent@example.com", // from
		"",                  // no username/auth
		"user@example.com",  // recipient
		"",                  // make default
		"n",                 // no test send
	}, "\n") + "\n"

	var stdout, stderr bytes.Buffer
	code := Run(context.Background(), []string{"setup", "--config", configPath, "email"}, strings.NewReader(input), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("code = %d stdout = %s stderr = %s", code, stdout.String(), stderr.String())
	}

	cfg, _, err := config.Load(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Default) != 1 || cfg.Default[0] != "email" {
		t.Fatalf("default = %#v", cfg.Default)
	}
	if len(cfg.Destinations) != 1 {
		t.Fatalf("destinations = %#v", cfg.Destinations)
	}
	destination := cfg.Destinations[0]
	if destination.Provider != "email.smtp" || destination.Host != "127.0.0.1" || destination.Port != 2525 {
		t.Fatalf("destination = %#v", destination)
	}
	if len(destination.To) != 1 || destination.To[0] != "user@example.com" {
		t.Fatalf("to = %#v", destination.To)
	}

	stdout.Reset()
	stderr.Reset()
	code = Run(context.Background(), []string{"status", "--config", configPath}, bytes.NewReader(nil), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("status code = %d stdout = %s stderr = %s", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stdout.String(), "email (email.smtp): ok") {
		t.Fatalf("status output = %s", stdout.String())
	}
}

func TestRunSetupIMessageWritesConfigAndStatusChecksIMSG(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.toml")
	imsg := writeFakeIMSG(t)
	input := strings.Join([]string{
		"",             // destination name
		imsg,           // cli path
		"",             // db path
		"+15555550123", // target
		"",             // service
		"",             // region
		"",             // make default
		"n",            // no test send
	}, "\n") + "\n"

	var stdout, stderr bytes.Buffer
	code := Run(context.Background(), []string{"setup", "--config", configPath, "imessage"}, strings.NewReader(input), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("code = %d stdout = %s stderr = %s", code, stdout.String(), stderr.String())
	}

	cfg, _, err := config.Load(configPath)
	if err != nil {
		t.Fatal(err)
	}
	destination := cfg.Destinations[0]
	if destination.Provider != "imessage.imsg" || destination.CliPath != imsg {
		t.Fatalf("destination = %#v", destination)
	}

	stdout.Reset()
	stderr.Reset()
	code = Run(context.Background(), []string{"status", "--config", configPath}, bytes.NewReader(nil), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("status code = %d stdout = %s stderr = %s", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stdout.String(), "imessage (imessage.imsg): ok") {
		t.Fatalf("status output = %s", stdout.String())
	}
}

func TestRunSetupMacOSWritesConfig(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.toml")
	input := strings.Join([]string{
		"",  // destination name
		"",  // make default
		"n", // no test send
	}, "\n") + "\n"

	var stdout, stderr bytes.Buffer
	code := Run(context.Background(), []string{"setup", "--config", configPath, "macos"}, strings.NewReader(input), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("code = %d stdout = %s stderr = %s", code, stdout.String(), stderr.String())
	}

	cfg, _, err := config.Load(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Default) != 1 || cfg.Default[0] != "macos" {
		t.Fatalf("default = %#v", cfg.Default)
	}
	if len(cfg.Destinations) != 1 {
		t.Fatalf("destinations = %#v", cfg.Destinations)
	}
	destination := cfg.Destinations[0]
	if destination.Name != "macos" || destination.Provider != "macos.notification" {
		t.Fatalf("destination = %#v", destination)
	}
}

func writeFakeIMSG(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "imsg")
	err := os.WriteFile(path, []byte(`#!/bin/sh
if [ "$1" = "rpc" ] && [ "$2" = "--help" ]; then
  echo "usage: imsg rpc"
  exit 0
fi
if [ "$1" = "rpc" ]; then
  while IFS= read -r line; do
    echo '{"jsonrpc":"2.0","id":1,"result":{"messageId":"msg-1"}}'
  done
  exit 0
fi
exit 1
`), 0700)
	if err != nil {
		t.Fatal(err)
	}
	return path
}
