package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadResolveTargetsAndSecrets(t *testing.T) {
	t.Setenv("SLACK_WEBHOOK_URL", "https://example.test/slack")
	path := filepath.Join(t.TempDir(), "agentnoti.toml")
	err := os.WriteFile(path, []byte(`
default = ["all"]

[[destinations]]
name = "work"
provider = "slack.webhook"
url = "env:SLACK_WEBHOOK_URL"

[[destinations]]
name = "phone"
provider = "telegram"
bot_token = "literal-token"
chat_id = "123"

[[routes]]
name = "all"
to = ["work", "phone"]
`), 0600)
	if err != nil {
		t.Fatal(err)
	}

	cfg, _, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	destinations, err := cfg.ResolveTargets(nil)
	if err != nil {
		t.Fatalf("ResolveTargets() error = %v", err)
	}
	if len(destinations) != 2 {
		t.Fatalf("len(destinations) = %d, want 2", len(destinations))
	}
	if destinations[0].URL != "https://example.test/slack" {
		t.Fatalf("destination URL = %q", destinations[0].URL)
	}
}

func TestResolveTargetsRejectsUnknownTarget(t *testing.T) {
	cfg := File{
		Destinations: []Destination{{Name: "work", Provider: "slack.webhook", URL: "x"}},
	}
	_, err := cfg.ResolveTargets([]string{"missing"})
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestDefaultSearchPathsPreferGlobalConfig(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "")
	paths := DefaultSearchPaths()
	if len(paths) < 2 {
		t.Fatalf("paths = %#v", paths)
	}
	if filepath.Base(paths[0]) != "config.toml" {
		t.Fatalf("first path = %q, want global config.toml", paths[0])
	}
	if paths[len(paths)-1] != "agentnoti.toml" {
		t.Fatalf("last path = %q, want agentnoti.toml", paths[len(paths)-1])
	}
}

func TestValidateRejectsRouteCycle(t *testing.T) {
	cfg := File{
		Routes: []Route{
			{Name: "a", To: []string{"b"}},
			{Name: "b", To: []string{"a"}},
		},
	}
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected error")
	}
}

func TestSaveAndResolveSecretFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	secretPath := SecretPath(path, "email-password")
	if err := WriteSecret(secretPath, "super-secret"); err != nil {
		t.Fatal(err)
	}
	cfg := File{
		Default: []string{"email"},
		Destinations: []Destination{{
			Name:     "email",
			Provider: "email.smtp",
			Host:     "smtp.example.com",
			From:     "agent@example.com",
			To:       []string{"user@example.com"},
			Username: "agent@example.com",
			Password: "file:" + secretPath,
		}},
	}
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	loaded, _, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	destinations, err := loaded.ResolveTargets(nil)
	if err != nil {
		t.Fatal(err)
	}
	if destinations[0].Password != "super-secret" {
		t.Fatalf("password = %q", destinations[0].Password)
	}
}
