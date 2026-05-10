package providers

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/steerlabs/agentnoti/internal/config"
)

const iMessageTextLimit = 8000

type IMessageIMSG struct{}

func (IMessageIMSG) ID() string { return "imessage.imsg" }

func (p IMessageIMSG) Validate(destination config.Destination) error {
	if len(destination.To) == 0 {
		return fmt.Errorf("%s destination %q requires at least one to target", p.ID(), destination.Name)
	}
	if err := validateIMessageService(destination.Service); err != nil {
		return fmt.Errorf("%s destination %q: %w", p.ID(), destination.Name, err)
	}
	for _, target := range destination.To {
		if strings.TrimSpace(target) == "" {
			return fmt.Errorf("%s destination %q has an empty to target", p.ID(), destination.Name)
		}
		if _, err := iMessageSendParams(target, "probe", destination); err != nil {
			return fmt.Errorf("%s destination %q target %q: %w", p.ID(), destination.Name, target, err)
		}
	}
	return nil
}

func (p IMessageIMSG) Send(ctx context.Context, destination config.Destination, plain string) (Receipt, error) {
	ctx, cancel := context.WithTimeout(ctx, timeoutFor(destination))
	defer cancel()

	client, err := startIMessageRPC(ctx, destination)
	if err != nil {
		return Receipt{}, err
	}
	defer client.stop()

	var ids []string
	for _, target := range destination.To {
		for _, chunk := range chunkText(plain, iMessageTextLimit) {
			params, err := iMessageSendParams(target, chunk, destination)
			if err != nil {
				return Receipt{}, err
			}
			result, err := client.request(ctx, "send", params)
			if err != nil {
				return Receipt{}, err
			}
			if id := iMessageMessageID(result); id != "" {
				ids = append(ids, id)
			}
		}
	}
	return Receipt{Provider: p.ID(), IDs: ids}, nil
}

func CheckIMessageRPC(ctx context.Context, destination config.Destination) error {
	cliPath := iMessageCliPath(destination)
	if _, err := exec.LookPath(cliPath); err != nil && !strings.Contains(cliPath, "/") {
		return fmt.Errorf("imsg not found in PATH")
	}

	checkCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(checkCtx, cliPath, "rpc", "--help")
	raw, err := cmd.CombinedOutput()
	if err != nil {
		text := strings.ToLower(strings.TrimSpace(string(raw)))
		if strings.Contains(text, "unknown command") && strings.Contains(text, "rpc") {
			return errors.New(`imsg does not support "rpc"; update imsg`)
		}
		if strings.TrimSpace(string(raw)) != "" {
			return fmt.Errorf("imsg rpc --help failed: %s", strings.TrimSpace(string(raw)))
		}
		return fmt.Errorf("imsg rpc --help failed: %w", err)
	}

	client, err := startIMessageRPC(checkCtx, destination)
	if err != nil {
		return err
	}
	defer client.stop()
	if _, err := client.request(checkCtx, "chats.list", map[string]any{"limit": 1}); err != nil {
		return err
	}
	return nil
}

func iMessageCliPath(destination config.Destination) string {
	cliPath := strings.TrimSpace(destination.CliPath)
	if cliPath == "" {
		return "imsg"
	}
	return config.ExpandPath(cliPath)
}

func iMessageSendParams(rawTarget, text string, destination config.Destination) (map[string]any, error) {
	target := strings.TrimSpace(rawTarget)
	if target == "" {
		return nil, errors.New("target is required")
	}

	service := strings.ToLower(strings.TrimSpace(destination.Service))
	if service == "" {
		service = "auto"
	}
	if err := validateIMessageService(service); err != nil {
		return nil, err
	}

	lower := strings.ToLower(target)
	for _, item := range []struct {
		prefix  string
		service string
	}{
		{"imessage:", "imessage"},
		{"sms:", "sms"},
		{"auto:", "auto"},
	} {
		if strings.HasPrefix(lower, item.prefix) {
			service = item.service
			target = strings.TrimSpace(target[len(item.prefix):])
			lower = strings.ToLower(target)
			break
		}
	}

	params := map[string]any{
		"text":    text,
		"service": service,
		"region":  iMessageRegion(destination),
	}
	switch {
	case hasAnyPrefix(lower, "chat_id:", "chatid:", "chat:"):
		value := target[strings.Index(target, ":")+1:]
		chatID, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
		if err != nil {
			return nil, errors.New("chat_id must be numeric")
		}
		params["chat_id"] = chatID
	case hasAnyPrefix(lower, "chat_guid:", "chatguid:", "guid:"):
		value := strings.TrimSpace(target[strings.Index(target, ":")+1:])
		if value == "" {
			return nil, errors.New("chat_guid is required")
		}
		params["chat_guid"] = value
	case hasAnyPrefix(lower, "chat_identifier:", "chatidentifier:", "chatident:"):
		value := strings.TrimSpace(target[strings.Index(target, ":")+1:])
		if value == "" {
			return nil, errors.New("chat_identifier is required")
		}
		params["chat_identifier"] = value
	default:
		params["to"] = target
	}
	return params, nil
}

func validateIMessageService(value string) error {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "auto", "imessage", "sms":
		return nil
	default:
		return errors.New("service must be auto, imessage, or sms")
	}
}

func iMessageRegion(destination config.Destination) string {
	region := strings.TrimSpace(destination.Region)
	if region == "" {
		return "US"
	}
	return region
}

func hasAnyPrefix(value string, prefixes ...string) bool {
	for _, prefix := range prefixes {
		if strings.HasPrefix(value, prefix) {
			return true
		}
	}
	return false
}

func iMessageMessageID(result map[string]any) string {
	for _, key := range []string{"messageId", "message_id", "id", "guid", "ok"} {
		value, ok := result[key]
		if !ok {
			continue
		}
		switch typed := value.(type) {
		case string:
			if strings.TrimSpace(typed) != "" {
				return strings.TrimSpace(typed)
			}
		case float64:
			if typed > 0 {
				return strconv.FormatInt(int64(typed), 10)
			}
		}
	}
	return ""
}

type iMessageRPCClient struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	lines  chan string
	done   chan error
	stderr *lockedBuffer
	nextID int
}

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return strings.TrimSpace(b.buf.String())
}

func startIMessageRPC(ctx context.Context, destination config.Destination) (*iMessageRPCClient, error) {
	args := []string{"rpc"}
	if dbPath := strings.TrimSpace(destination.DBPath); dbPath != "" {
		args = append(args, "--db", config.ExpandPath(dbPath))
	}
	cmd := exec.CommandContext(ctx, iMessageCliPath(destination), args...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}

	stderr := &lockedBuffer{}
	if err := cmd.Start(); err != nil {
		return nil, err
	}

	client := &iMessageRPCClient{
		cmd:    cmd,
		stdin:  stdin,
		lines:  make(chan string),
		done:   make(chan error, 1),
		stderr: stderr,
		nextID: 1,
	}
	go scanLines(stdout, client.lines)
	go func() {
		_, _ = io.Copy(stderr, stderrPipe)
	}()
	go func() {
		client.done <- cmd.Wait()
	}()
	return client, nil
}

func scanLines(reader io.Reader, lines chan<- string) {
	defer close(lines)
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line != "" {
			lines <- line
		}
	}
}

func (c *iMessageRPCClient) request(ctx context.Context, method string, params map[string]any) (map[string]any, error) {
	id := c.nextID
	c.nextID++
	payload := map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  method,
		"params":  params,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	raw = append(raw, '\n')
	if _, err := c.stdin.Write(raw); err != nil {
		return nil, err
	}

	lines := c.lines
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case err := <-c.done:
			if err != nil {
				if stderr := c.stderr.String(); stderr != "" {
					return nil, fmt.Errorf("imsg rpc exited: %w: %s", err, stderr)
				}
				return nil, fmt.Errorf("imsg rpc exited: %w", err)
			}
			return nil, errors.New("imsg rpc exited")
		case line, ok := <-lines:
			if !ok {
				lines = nil
				continue
			}
			result, matched, err := parseIMessageRPCLine(line, id)
			if err != nil {
				return nil, err
			}
			if matched {
				return result, nil
			}
		}
	}
}

func parseIMessageRPCLine(line string, id int) (map[string]any, bool, error) {
	var response struct {
		ID     any            `json:"id"`
		Result map[string]any `json:"result"`
		Error  *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
			Data    any    `json:"data"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(line), &response); err != nil {
		return nil, false, fmt.Errorf("parse imsg rpc response: %w", err)
	}
	if !rpcIDMatches(response.ID, id) {
		return nil, false, nil
	}
	if response.Error != nil {
		message := strings.TrimSpace(response.Error.Message)
		if message == "" {
			message = "imsg rpc error"
		}
		if response.Error.Data != nil {
			message = fmt.Sprintf("%s: %v", message, response.Error.Data)
		}
		return nil, true, errors.New(message)
	}
	if response.Result == nil {
		return map[string]any{}, true, nil
	}
	return response.Result, true, nil
}

func rpcIDMatches(value any, id int) bool {
	switch typed := value.(type) {
	case float64:
		return int(typed) == id
	case string:
		return typed == strconv.Itoa(id)
	default:
		return false
	}
}

func (c *iMessageRPCClient) stop() {
	_ = c.stdin.Close()
	select {
	case <-c.done:
	case <-time.After(500 * time.Millisecond):
		if c.cmd.Process != nil {
			_ = c.cmd.Process.Kill()
		}
	}
}
