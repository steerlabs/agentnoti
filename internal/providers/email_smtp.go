package providers

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"strconv"
	"strings"
	"time"

	"github.com/steerlabs/agentnoti/internal/config"
)

const defaultSMTPPort = 587

type EmailSMTP struct{}

func (EmailSMTP) ID() string { return "email.smtp" }

func (p EmailSMTP) Validate(destination config.Destination) error {
	if strings.TrimSpace(destination.Host) == "" {
		return fmt.Errorf("%s destination %q requires host", p.ID(), destination.Name)
	}
	if strings.TrimSpace(destination.From) == "" {
		return fmt.Errorf("%s destination %q requires from", p.ID(), destination.Name)
	}
	if len(destination.To) == 0 {
		return fmt.Errorf("%s destination %q requires at least one to address", p.ID(), destination.Name)
	}
	if strings.TrimSpace(destination.Username) != "" && strings.TrimSpace(destination.Password) == "" {
		return fmt.Errorf("%s destination %q requires password when username is set", p.ID(), destination.Name)
	}
	if strings.TrimSpace(destination.Password) != "" && strings.TrimSpace(destination.Username) == "" {
		return fmt.Errorf("%s destination %q requires username when password is set", p.ID(), destination.Name)
	}
	if _, err := normalizeTLSMode(destination.TLS); err != nil {
		return fmt.Errorf("%s destination %q: %w", p.ID(), destination.Name, err)
	}
	if _, err := parseSingleAddress(destination.From); err != nil {
		return fmt.Errorf("%s destination %q from: %w", p.ID(), destination.Name, err)
	}
	if _, err := parseAddressList(destination.To); err != nil {
		return fmt.Errorf("%s destination %q to: %w", p.ID(), destination.Name, err)
	}
	return nil
}

func (p EmailSMTP) Send(ctx context.Context, destination config.Destination, plain string) (Receipt, error) {
	ctx, cancel := context.WithTimeout(ctx, timeoutFor(destination))
	defer cancel()

	if err := sendSMTP(ctx, destination, plain); err != nil {
		return Receipt{}, err
	}
	return Receipt{Provider: p.ID()}, nil
}

func sendSMTP(ctx context.Context, destination config.Destination, plain string) error {
	host := strings.TrimSpace(destination.Host)
	port := destination.Port
	if port <= 0 {
		port = defaultSMTPPort
	}
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	mode, err := normalizeTLSMode(destination.TLS)
	if err != nil {
		return err
	}
	if mode == "auto" && port == 465 {
		mode = "implicit"
	}

	conn, secure, err := dialSMTP(ctx, addr, host, mode)
	if err != nil {
		return err
	}
	client, err := smtp.NewClient(conn, host)
	if err != nil {
		_ = conn.Close()
		return err
	}
	defer client.Close()

	if mode != "implicit" && mode != "none" {
		started, err := maybeStartTLS(client, host, mode)
		if err != nil {
			return err
		}
		secure = secure || started
	}

	username := strings.TrimSpace(destination.Username)
	password := strings.TrimSpace(destination.Password)
	if username != "" {
		if !secure && !isLocalSMTPHost(host) {
			return errors.New("smtp auth requires TLS; use tls=starttls or tls=implicit")
		}
		if err := client.Auth(plainAuth(username, password)); err != nil {
			return err
		}
	}

	from, err := parseSingleAddress(destination.From)
	if err != nil {
		return err
	}
	to, err := parseAddressList(destination.To)
	if err != nil {
		return err
	}

	if err := client.Mail(from.Address); err != nil {
		return err
	}
	for _, recipient := range to {
		if err := client.Rcpt(recipient.Address); err != nil {
			return err
		}
	}
	writer, err := client.Data()
	if err != nil {
		return err
	}
	if _, err := io.WriteString(writer, buildEmailMessage(from, to, emailSubject(destination), plain)); err != nil {
		_ = writer.Close()
		return err
	}
	if err := writer.Close(); err != nil {
		return err
	}
	return client.Quit()
}

func dialSMTP(ctx context.Context, addr, host, mode string) (net.Conn, bool, error) {
	dialer := &net.Dialer{}
	switch mode {
	case "implicit":
		tlsDialer := tls.Dialer{NetDialer: dialer, Config: tlsConfig(host)}
		conn, err := tlsDialer.DialContext(ctx, "tcp", addr)
		return conn, true, err
	default:
		conn, err := dialer.DialContext(ctx, "tcp", addr)
		return conn, false, err
	}
}

func maybeStartTLS(client *smtp.Client, host, mode string) (bool, error) {
	ok, _ := client.Extension("STARTTLS")
	if !ok {
		if mode == "starttls" {
			return false, errors.New("smtp server does not advertise STARTTLS")
		}
		return false, nil
	}
	if err := client.StartTLS(tlsConfig(host)); err != nil {
		return false, err
	}
	return true, nil
}

func tlsConfig(host string) *tls.Config {
	return &tls.Config{
		MinVersion: tls.VersionTLS12,
		ServerName: host,
	}
}

type smtpPlainAuth struct {
	username string
	password string
}

func plainAuth(username, password string) smtp.Auth {
	return smtpPlainAuth{username: username, password: password}
}

func (a smtpPlainAuth) Start(*smtp.ServerInfo) (string, []byte, error) {
	return "PLAIN", []byte("\x00" + a.username + "\x00" + a.password), nil
}

func (a smtpPlainAuth) Next(_ []byte, more bool) ([]byte, error) {
	if more {
		return nil, errors.New("unexpected SMTP auth challenge")
	}
	return nil, nil
}

func normalizeTLSMode(value string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "auto":
		return "auto", nil
	case "starttls", "implicit", "none":
		return strings.ToLower(strings.TrimSpace(value)), nil
	default:
		return "", fmt.Errorf("tls must be auto, starttls, implicit, or none")
	}
}

func isLocalSMTPHost(host string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	return host == "localhost" || host == "127.0.0.1" || host == "::1" || host == "[::1]"
}

func parseSingleAddress(value string) (*mail.Address, error) {
	address, err := mail.ParseAddress(strings.TrimSpace(value))
	if err != nil {
		return nil, err
	}
	return address, nil
}

func parseAddressList(values []string) ([]*mail.Address, error) {
	var out []*mail.Address
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		parsed, err := mail.ParseAddressList(value)
		if err != nil {
			return nil, err
		}
		out = append(out, parsed...)
	}
	if len(out) == 0 {
		return nil, errors.New("at least one address is required")
	}
	return out, nil
}

func emailSubject(destination config.Destination) string {
	subject := strings.TrimSpace(destination.Subject)
	if subject == "" {
		return "agentnoti notification"
	}
	return subject
}

func buildEmailMessage(from *mail.Address, to []*mail.Address, subject, plain string) string {
	var b strings.Builder
	headers := []struct {
		key   string
		value string
	}{
		{"From", from.String()},
		{"To", addressHeader(to)},
		{"Subject", mime.QEncoding.Encode("utf-8", subject)},
		{"Date", time.Now().Format(time.RFC1123Z)},
		{"MIME-Version", "1.0"},
		{"Content-Type", `text/plain; charset="utf-8"`},
		{"Content-Transfer-Encoding", "8bit"},
		{"X-Agentnoti", "agentnoti"},
	}
	for _, header := range headers {
		b.WriteString(header.key)
		b.WriteString(": ")
		b.WriteString(strings.ReplaceAll(header.value, "\n", " "))
		b.WriteString("\r\n")
	}
	b.WriteString("\r\n")
	b.WriteString(normalizeEmailBody(plain))
	return b.String()
}

func addressHeader(addresses []*mail.Address) string {
	parts := make([]string, 0, len(addresses))
	for _, address := range addresses {
		parts = append(parts, address.String())
	}
	return strings.Join(parts, ", ")
}

func normalizeEmailBody(value string) string {
	value = strings.ReplaceAll(value, "\r\n", "\n")
	value = strings.ReplaceAll(value, "\r", "\n")
	return strings.ReplaceAll(value, "\n", "\r\n")
}
