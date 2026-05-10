package providers

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/steerlabs/agentnoti/internal/config"
)

func TestSlackWebhookSend(t *testing.T) {
	var got struct {
		Text string `json:"text"`
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Fatalf("method = %s", r.Method)
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()

	receipt, err := (SlackWebhook{}).Send(context.Background(), config.Destination{
		Name:     "work",
		Provider: "slack.webhook",
		URL:      server.URL,
	}, "hello")
	if err != nil {
		t.Fatalf("Send() error = %v", err)
	}
	if receipt.Provider != "slack.webhook" || got.Text != "hello" {
		t.Fatalf("receipt=%#v got=%#v", receipt, got)
	}
}

func TestDiscordWebhookSendReturnsID(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("wait") != "true" {
			t.Fatalf("wait = %q", r.URL.Query().Get("wait"))
		}
		var got struct {
			Content         string `json:"content"`
			AllowedMentions struct {
				Parse []string `json:"parse"`
			} `json:"allowed_mentions"`
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		if got.Content != "hello" || len(got.AllowedMentions.Parse) != 0 {
			t.Fatalf("unexpected payload: %#v", got)
		}
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"id":"msg-1"}`))
	}))
	defer server.Close()

	receipt, err := (DiscordWebhook{}).Send(context.Background(), config.Destination{
		Name:     "discord",
		Provider: "discord.webhook",
		URL:      server.URL,
	}, "hello")
	if err != nil {
		t.Fatalf("Send() error = %v", err)
	}
	if len(receipt.IDs) != 1 || receipt.IDs[0] != "msg-1" {
		t.Fatalf("receipt = %#v", receipt)
	}
}

func TestTelegramSend(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/bottoken/sendMessage" {
			t.Fatalf("path = %s", r.URL.Path)
		}
		var got struct {
			ChatID string `json:"chat_id"`
			Text   string `json:"text"`
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		if got.ChatID != "123" || got.Text != "hello" {
			t.Fatalf("unexpected payload: %#v", got)
		}
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":42}}`))
	}))
	defer server.Close()

	receipt, err := (Telegram{}).Send(context.Background(), config.Destination{
		Name:     "phone",
		Provider: "telegram",
		APIURL:   server.URL,
		BotToken: "token",
		ChatID:   "123",
	}, "hello")
	if err != nil {
		t.Fatalf("Send() error = %v", err)
	}
	if len(receipt.IDs) != 1 || receipt.IDs[0] != "42" {
		t.Fatalf("receipt = %#v", receipt)
	}
}

func TestEmailSMTPSend(t *testing.T) {
	addr, message, stop := startFakeSMTPServer(t)
	defer stop()
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}

	receipt, err := (EmailSMTP{}).Send(context.Background(), config.Destination{
		Name:     "email",
		Provider: "email.smtp",
		Host:     host,
		Port:     mustAtoi(t, port),
		TLS:      "none",
		From:     "Agentnoti <agent@example.com>",
		To:       []string{"user@example.com"},
		Subject:  "Done",
	}, "hello from agentnoti")
	if err != nil {
		t.Fatalf("Send() error = %v", err)
	}
	if receipt.Provider != "email.smtp" {
		t.Fatalf("receipt = %#v", receipt)
	}
	got := <-message
	for _, want := range []string{
		"From: \"Agentnoti\" <agent@example.com>",
		"To: <user@example.com>",
		"Subject: Done",
		"hello from agentnoti",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("message missing %q:\n%s", want, got)
		}
	}
}

func TestIMessageIMSGSend(t *testing.T) {
	imsg := writeFakeIMSG(t)
	receipt, err := (IMessageIMSG{}).Send(context.Background(), config.Destination{
		Name:     "imessage",
		Provider: "imessage.imsg",
		CliPath:  imsg,
		To:       []string{"+15555550123"},
		Service:  "auto",
	}, "hello")
	if err != nil {
		t.Fatalf("Send() error = %v", err)
	}
	if len(receipt.IDs) != 1 || receipt.IDs[0] != "msg-1" {
		t.Fatalf("receipt = %#v", receipt)
	}
	if err := CheckIMessageRPC(context.Background(), config.Destination{CliPath: imsg}); err != nil {
		t.Fatalf("CheckIMessageRPC() error = %v", err)
	}
}

func TestMacOSNotificationArgsPassValuesAsArguments(t *testing.T) {
	message := `hello "quotes" $PATH`
	args := macOSNotificationArgs(message)

	if len(args) < 2 {
		t.Fatalf("args too short: %#v", args)
	}
	if args[len(args)-2] != "--" {
		t.Fatalf("missing argument separator: %#v", args)
	}
	if got := args[len(args)-1]; got != message {
		t.Fatalf("message arg = %q", got)
	}
	for i := 0; i < len(args)-2; i += 2 {
		if args[i] != "-e" {
			t.Fatalf("script arg %d = %q, want -e", i, args[i])
		}
	}
}

func startFakeSMTPServer(t *testing.T) (string, <-chan string, func()) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	messages := make(chan string, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		reader := bufio.NewReader(conn)
		writeLine := func(line string) {
			_, _ = conn.Write([]byte(line + "\r\n"))
		}
		writeLine("220 localhost ESMTP")
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				return
			}
			upper := strings.ToUpper(strings.TrimSpace(line))
			switch {
			case strings.HasPrefix(upper, "EHLO"):
				_, _ = conn.Write([]byte("250-localhost\r\n250 OK\r\n"))
			case strings.HasPrefix(upper, "HELO"):
				writeLine("250 OK")
			case strings.HasPrefix(upper, "MAIL FROM:"):
				writeLine("250 OK")
			case strings.HasPrefix(upper, "RCPT TO:"):
				writeLine("250 OK")
			case strings.HasPrefix(upper, "DATA"):
				writeLine("354 End data with <CR><LF>.<CR><LF>")
				var body strings.Builder
				for {
					dataLine, err := reader.ReadString('\n')
					if err != nil {
						return
					}
					if strings.TrimSpace(dataLine) == "." {
						break
					}
					body.WriteString(dataLine)
				}
				messages <- body.String()
				writeLine("250 OK")
			case strings.HasPrefix(upper, "QUIT"):
				writeLine("221 Bye")
				return
			default:
				writeLine("250 OK")
			}
		}
	}()
	stop := func() {
		_ = listener.Close()
		<-done
	}
	return listener.Addr().String(), messages, stop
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

func mustAtoi(t *testing.T, value string) int {
	t.Helper()
	parsed, err := strconv.Atoi(value)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}
