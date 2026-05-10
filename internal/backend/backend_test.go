package backend

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/steerlabs/agentnoti/pkg/protocol"
)

func TestSelectDefaultsToLocal(t *testing.T) {
	selection, err := Select(Options{})
	if err != nil {
		t.Fatal(err)
	}
	if selection.Mode != ModeLocal || selection.Local == nil {
		t.Fatalf("selection = %#v", selection)
	}
}

func TestSelectRemoteFromEnv(t *testing.T) {
	t.Setenv(EnvRemoteURL, "https://example.test/agentnoti")
	t.Setenv(EnvToken, "token")
	selection, err := Select(Options{})
	if err != nil {
		t.Fatal(err)
	}
	if selection.Mode != ModeRemote || selection.Remote == nil {
		t.Fatalf("selection = %#v", selection)
	}
}

func TestRemoteRejectsInvalidContext(t *testing.T) {
	_, err := NewRemote(RemoteOptions{
		BaseURL:     "https://example.test/agentnoti",
		Token:       "token",
		ContextJSON: `{"agent_id":123}`,
	})
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestRemoteRejectsNonLoopbackHTTP(t *testing.T) {
	_, err := NewRemote(RemoteOptions{
		BaseURL: "http://example.test/agentnoti",
		Token:   "token",
	})
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestRemoteAllowsLoopbackHTTP(t *testing.T) {
	_, err := NewRemote(RemoteOptions{
		BaseURL: "http://127.0.0.1:8080/agentnoti",
		Token:   "token",
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestRemoteRejectsQueryAndFragmentInBaseURL(t *testing.T) {
	for _, baseURL := range []string{
		"https://example.test/agentnoti?token=bad",
		"https://example.test/agentnoti#frag",
	} {
		_, err := NewRemote(RemoteOptions{
			BaseURL: baseURL,
			Token:   "token",
		})
		if err == nil {
			t.Fatalf("expected error for %s", baseURL)
		}
	}
}

func TestRemoteSendValidatesRequest(t *testing.T) {
	remote, err := NewRemote(RemoteOptions{
		BaseURL: "https://example.test/agentnoti",
		Token:   "token",
	})
	if err != nil {
		t.Fatal(err)
	}
	result := remote.Send(context.Background(), protocol.NotificationRequest{Plain: ""})
	if result.OK || result.Error == "" {
		t.Fatalf("result = %#v", result)
	}
}

func TestRemoteSendNormalizesEmptyArrays(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer server.Close()

	remote, err := NewRemote(RemoteOptions{
		BaseURL: server.URL,
		Token:   "token",
	})
	if err != nil {
		t.Fatal(err)
	}
	result := remote.Send(context.Background(), protocol.NotificationRequest{Plain: "hello"})
	if !result.OK || result.Sent == nil || result.Failed == nil {
		raw, _ := json.Marshal(result)
		t.Fatalf("result = %s", raw)
	}
}
