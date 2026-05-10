package setup

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"strconv"
	"strings"

	"github.com/steerlabs/agentnoti/internal/config"
	"github.com/steerlabs/agentnoti/internal/core"
	"github.com/steerlabs/agentnoti/internal/providers"
	"github.com/steerlabs/agentnoti/internal/schema"
)

var ErrStatusFailed = errors.New("status failed")

type Options struct {
	ConfigPath string
	Provider   string
	Stdin      io.Reader
	Stdout     io.Writer
	Stderr     io.Writer
}

type providerChoice struct {
	ID          string
	Label       string
	DefaultName string
}

var providerChoices = []providerChoice{
	{ID: "telegram", Label: "Telegram", DefaultName: "telegram"},
	{ID: "discord.webhook", Label: "Discord webhook", DefaultName: "discord"},
	{ID: "slack.webhook", Label: "Slack webhook", DefaultName: "slack"},
	{ID: "email.smtp", Label: "Email (SMTP)", DefaultName: "email"},
	{ID: "imessage.imsg", Label: "iMessage (imsg)", DefaultName: "imessage"},
	{ID: "macos.notification", Label: "macOS notification", DefaultName: "macos"},
	{ID: "webhook", Label: "Generic webhook", DefaultName: "webhook"},
}

func Run(ctx context.Context, opts Options) error {
	r := newRunner(opts)
	cfg, path, existed, err := config.LoadOrNewForWrite(opts.ConfigPath)
	if err != nil {
		return err
	}
	if existed {
		r.printf("Using config: %s\n\n", path)
	} else {
		r.printf("Creating config: %s\n\n", path)
	}

	providerID, err := r.resolveProvider(opts.Provider)
	if err != nil {
		return err
	}
	destination, err := r.collectDestination(ctx, cfg, path, providerID)
	if err != nil {
		return err
	}

	cfg.UpsertDestination(destination)
	if !containsString(cfg.Default, destination.Name) {
		makeDefault, err := r.askBool("Send here by default", len(cfg.Default) == 0)
		if err != nil {
			return err
		}
		if makeDefault {
			cfg.SetDefault(destination.Name)
		}
	}

	if err := config.Save(path, cfg); err != nil {
		return err
	}
	r.printf("\nSaved destination %q (%s).\n", destination.Name, destination.Provider)

	sendTest, err := r.askBool("Send a test notification now", true)
	if err != nil {
		return err
	}
	if !sendTest {
		r.printf("Done. Try it with: agentnoti send --plain \"hello\" --to %s\n", destination.Name)
		return nil
	}

	testCfg, _, err := config.Load(path)
	if err != nil {
		return err
	}
	result := core.NewSender(testCfg, providers.DefaultRegistry()).Send(ctx, schema.NotificationRequest{
		To:    []string{destination.Name},
		Plain: "agentnoti test notification",
	})
	if !result.OK {
		r.printf("Config was saved, but the test send failed:\n")
		for _, failure := range result.Failed {
			r.printf("- %s: %s\n", failure.To, failure.Error)
		}
		if result.Error != "" {
			r.printf("- %s\n", result.Error)
		}
		return errors.New("test notification failed")
	}
	r.printf("Test sent. You can now use: agentnoti send --plain \"hello\"\n")
	return nil
}

func Status(ctx context.Context, opts Options) error {
	out := opts.Stdout
	if out == nil {
		out = io.Discard
	}
	cfg, path, err := config.Load(opts.ConfigPath)
	if err != nil {
		if strings.Contains(err.Error(), "config not found") {
			fmt.Fprintf(out, "agentnoti is not configured yet.\nRun: agentnoti setup\n")
			return ErrStatusFailed
		}
		return err
	}

	fmt.Fprintf(out, "Config: %s\n", path)
	if len(cfg.Default) > 0 {
		fmt.Fprintf(out, "Default: %s\n", strings.Join(cfg.Default, ", "))
	} else {
		fmt.Fprintf(out, "Default: none\n")
	}
	if len(cfg.Destinations) == 0 {
		fmt.Fprintf(out, "\nNo destinations configured.\nRun: agentnoti setup\n")
		return ErrStatusFailed
	}

	registry := providers.DefaultRegistry()
	ok := true
	fmt.Fprintf(out, "\nDestinations:\n")
	for _, destination := range cfg.Destinations {
		state := "ok"
		detail := ""
		resolved, err := destination.ResolveSecrets()
		if err != nil {
			ok = false
			state = "error"
			detail = err.Error()
		} else {
			provider, err := registry.Get(resolved.Provider)
			if err != nil {
				ok = false
				state = "error"
				detail = err.Error()
			} else if err := provider.Validate(resolved); err != nil {
				ok = false
				state = "error"
				detail = err.Error()
			} else if resolved.Provider == "imessage.imsg" {
				if err := providers.CheckIMessageRPC(ctx, resolved); err != nil {
					ok = false
					state = "needs attention"
					detail = err.Error()
				}
			}
		}
		if detail == "" {
			fmt.Fprintf(out, "- %s (%s): %s\n", destination.Name, destination.Provider, state)
		} else {
			fmt.Fprintf(out, "- %s (%s): %s - %s\n", destination.Name, destination.Provider, state, detail)
		}
	}
	if !ok {
		return ErrStatusFailed
	}
	return nil
}

type runner struct {
	in  *bufio.Reader
	out io.Writer
}

func newRunner(opts Options) *runner {
	stdin := opts.Stdin
	if stdin == nil {
		stdin = strings.NewReader("")
	}
	stdout := opts.Stdout
	if stdout == nil {
		stdout = io.Discard
	}
	return &runner{
		in:  bufio.NewReader(stdin),
		out: stdout,
	}
}

func (r *runner) resolveProvider(raw string) (string, error) {
	if strings.TrimSpace(raw) != "" {
		return normalizeProvider(raw)
	}
	r.printf("Choose where agentnoti should send notifications:\n")
	for i, choice := range providerChoices {
		r.printf("  %d) %s\n", i+1, choice.Label)
	}
	answer, err := r.ask("Provider", "telegram")
	if err != nil {
		return "", err
	}
	return normalizeProvider(answer)
}

func normalizeProvider(value string) (string, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	if n, err := strconv.Atoi(value); err == nil && n >= 1 && n <= len(providerChoices) {
		return providerChoices[n-1].ID, nil
	}
	aliases := map[string]string{
		"slack":              "slack.webhook",
		"slack.webhook":      "slack.webhook",
		"discord":            "discord.webhook",
		"discord.webhook":    "discord.webhook",
		"telegram":           "telegram",
		"tg":                 "telegram",
		"email":              "email.smtp",
		"smtp":               "email.smtp",
		"email.smtp":         "email.smtp",
		"imessage":           "imessage.imsg",
		"imsg":               "imessage.imsg",
		"imessage.imsg":      "imessage.imsg",
		"mac":                "macos.notification",
		"macos":              "macos.notification",
		"macos.notification": "macos.notification",
		"desktop":            "macos.notification",
		"notification":       "macos.notification",
		"notifications":      "macos.notification",
		"local":              "macos.notification",
		"webhook":            "webhook",
		"http":               "webhook",
	}
	if provider, ok := aliases[value]; ok {
		return provider, nil
	}
	return "", fmt.Errorf("unknown provider %q", value)
}

func defaultNameForProvider(providerID string) string {
	for _, choice := range providerChoices {
		if choice.ID == providerID {
			return choice.DefaultName
		}
	}
	return "notify"
}

func (r *runner) collectDestination(ctx context.Context, cfg config.File, configPath, providerID string) (config.Destination, error) {
	defaultName := defaultNameForProvider(providerID)
	name, err := r.askRequired("Destination name", defaultName)
	if err != nil {
		return config.Destination{}, err
	}
	current := findDestination(cfg, name)

	switch providerID {
	case "slack.webhook":
		return r.collectWebhookDestination(configPath, current, name, providerID, "Slack webhook URL")
	case "discord.webhook":
		return r.collectWebhookDestination(configPath, current, name, providerID, "Discord webhook URL")
	case "webhook":
		return r.collectWebhookDestination(configPath, current, name, providerID, "Webhook URL")
	case "telegram":
		return r.collectTelegramDestination(ctx, configPath, current, name)
	case "email.smtp":
		return r.collectEmailDestination(configPath, current, name)
	case "imessage.imsg":
		return r.collectIMessageDestination(current, name)
	case "macos.notification":
		return r.collectMacOSNotificationDestination(name), nil
	default:
		return config.Destination{}, fmt.Errorf("setup is not implemented for %s", providerID)
	}
}

func (r *runner) collectWebhookDestination(configPath string, current config.Destination, name, providerID, label string) (config.Destination, error) {
	urlRef, err := r.askSecret(label, current.URL, configPath, name+"-url", true)
	if err != nil {
		return config.Destination{}, err
	}
	return config.Destination{Name: name, Provider: providerID, URL: urlRef}, nil
}

func (r *runner) collectTelegramDestination(ctx context.Context, configPath string, current config.Destination, name string) (config.Destination, error) {
	r.printf("Telegram setup:\n")
	r.printf("1. Open Telegram and chat with @BotFather.\n")
	r.printf("2. Create or select a bot and paste its token here.\n")
	r.printf("3. DM your bot once so agentnoti can find the chat id.\n\n")

	tokenRef, err := r.askSecret("Telegram bot token", current.BotToken, configPath, name+"-bot-token", true)
	if err != nil {
		return config.Destination{}, err
	}
	chatID, err := r.ask("Telegram chat ID (empty to discover from latest bot update)", current.ChatID)
	if err != nil {
		return config.Destination{}, err
	}
	if strings.TrimSpace(chatID) == "" {
		if _, err := r.ask("DM your bot now, then press Enter", "ready"); err != nil {
			return config.Destination{}, err
		}
		token, err := config.ResolveValue(tokenRef)
		if err != nil {
			return config.Destination{}, err
		}
		discovered, err := discoverTelegramChatID(ctx, token)
		if err != nil {
			return config.Destination{}, err
		}
		chatID = discovered
		r.printf("Found Telegram chat ID: %s\n", chatID)
	}
	return config.Destination{
		Name:     name,
		Provider: "telegram",
		BotToken: tokenRef,
		ChatID:   strings.TrimSpace(chatID),
	}, nil
}

func (r *runner) collectEmailDestination(configPath string, current config.Destination, name string) (config.Destination, error) {
	presetDefault := inferEmailPreset(current)
	preset, err := r.ask("SMTP preset (gmail, fastmail, custom)", presetDefault)
	if err != nil {
		return config.Destination{}, err
	}
	preset = strings.ToLower(strings.TrimSpace(preset))
	if preset == "" {
		preset = "custom"
	}

	host := strings.TrimSpace(current.Host)
	port := current.Port
	switch preset {
	case "gmail":
		host = "smtp.gmail.com"
		port = 587
		r.printf("Gmail tip: use your full email as the username. Accounts with 2-Step Verification usually need an app password.\n")
	case "fastmail":
		host = "smtp.fastmail.com"
		port = 465
		r.printf("Fastmail tip: use your full Fastmail username and an app-specific password.\n")
	case "custom":
		host, err = r.askRequired("SMTP host", host)
		if err != nil {
			return config.Destination{}, err
		}
		port, err = r.askInt("SMTP port", intDefault(port, defaultSMTPPort()))
		if err != nil {
			return config.Destination{}, err
		}
	default:
		return config.Destination{}, fmt.Errorf("unknown SMTP preset %q", preset)
	}
	if host == "" {
		host, err = r.askRequired("SMTP host", "")
		if err != nil {
			return config.Destination{}, err
		}
	}
	if port <= 0 {
		port = defaultSMTPPort()
	}

	fromDefault := current.From
	if fromDefault == "" {
		fromDefault = current.Username
	}
	from, err := r.askRequired("From email", fromDefault)
	if err != nil {
		return config.Destination{}, err
	}
	usernameDefault := current.Username
	username, err := r.ask("SMTP username (empty for no auth)", usernameDefault)
	if err != nil {
		return config.Destination{}, err
	}
	passwordRef := ""
	if strings.TrimSpace(username) != "" {
		passwordRef, err = r.askSecret("SMTP password or app password", current.Password, configPath, name+"-smtp-password", true)
		if err != nil {
			return config.Destination{}, err
		}
	}
	toRaw, err := r.askRequired("Recipient email(s), comma-separated", strings.Join(current.To, ", "))
	if err != nil {
		return config.Destination{}, err
	}
	return config.Destination{
		Name:     name,
		Provider: "email.smtp",
		Host:     host,
		Port:     port,
		Username: strings.TrimSpace(username),
		Password: passwordRef,
		From:     strings.TrimSpace(from),
		To:       splitCSV(toRaw),
		TLS:      "auto",
	}, nil
}

func (r *runner) collectIMessageDestination(current config.Destination, name string) (config.Destination, error) {
	r.printf("iMessage setup uses imsg on a Mac signed into Messages.\n")
	r.printf("If macOS asks for Full Disk Access or Automation permission, approve it and rerun the test.\n\n")

	defaultCLI := current.CliPath
	if defaultCLI == "" {
		if path, err := exec.LookPath("imsg"); err == nil {
			defaultCLI = path
		} else {
			defaultCLI = "imsg"
		}
	}
	cliPath, err := r.askRequired("imsg CLI path", defaultCLI)
	if err != nil {
		return config.Destination{}, err
	}
	dbPath, err := r.ask("Messages DB path (optional)", current.DBPath)
	if err != nil {
		return config.Destination{}, err
	}
	toRaw, err := r.askRequired("iMessage target(s), comma-separated", strings.Join(current.To, ", "))
	if err != nil {
		return config.Destination{}, err
	}
	service, err := r.ask("Service (auto, imessage, sms)", stringDefault(current.Service, "auto"))
	if err != nil {
		return config.Destination{}, err
	}
	region, err := r.ask("Region", stringDefault(current.Region, "US"))
	if err != nil {
		return config.Destination{}, err
	}
	return config.Destination{
		Name:     name,
		Provider: "imessage.imsg",
		CliPath:  strings.TrimSpace(cliPath),
		DBPath:   strings.TrimSpace(dbPath),
		To:       splitCSV(toRaw),
		Service:  strings.TrimSpace(service),
		Region:   strings.TrimSpace(region),
	}, nil
}

func (r *runner) collectMacOSNotificationDestination(name string) config.Destination {
	r.printf("macOS setup sends local notifications on this Mac using Notification Center.\n")
	r.printf("The first test may make macOS ask for notification permission for the app running agentnoti.\n\n")

	return config.Destination{
		Name:     name,
		Provider: "macos.notification",
	}
}

func findDestination(cfg config.File, name string) config.Destination {
	for _, destination := range cfg.Destinations {
		if strings.TrimSpace(destination.Name) == strings.TrimSpace(name) {
			return destination
		}
	}
	return config.Destination{}
}

func inferEmailPreset(destination config.Destination) string {
	switch strings.ToLower(strings.TrimSpace(destination.Host)) {
	case "smtp.gmail.com":
		return "gmail"
	case "smtp.fastmail.com":
		return "fastmail"
	default:
		return "custom"
	}
}

func defaultSMTPPort() int {
	return 587
}

func intDefault(value, fallback int) int {
	if value > 0 {
		return value
	}
	return fallback
}

func stringDefault(value, fallback string) string {
	if strings.TrimSpace(value) != "" {
		return value
	}
	return fallback
}

func (r *runner) askSecret(prompt, current, configPath, secretName string, required bool) (string, error) {
	if strings.TrimSpace(current) != "" {
		value, err := r.ask(prompt+" (empty keeps current)", "")
		if err != nil {
			return "", err
		}
		if strings.TrimSpace(value) == "" {
			return current, nil
		}
		return secretReference(configPath, secretName, value)
	}
	if required {
		value, err := r.askRequired(prompt, "")
		if err != nil {
			return "", err
		}
		return secretReference(configPath, secretName, value)
	}
	value, err := r.ask(prompt, "")
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(value) == "" {
		return "", nil
	}
	return secretReference(configPath, secretName, value)
}

func secretReference(configPath, name, value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", errors.New("secret value is empty")
	}
	if strings.HasPrefix(value, "env:") || strings.HasPrefix(value, "file:") {
		return value, nil
	}
	path := config.SecretPath(configPath, name)
	if err := config.WriteSecret(path, value); err != nil {
		return "", err
	}
	return "file:" + path, nil
}

func (r *runner) askRequired(prompt, defaultValue string) (string, error) {
	for {
		value, err := r.ask(prompt, defaultValue)
		if err != nil {
			return "", err
		}
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value), nil
		}
		r.printf("Please enter a value.\n")
	}
}

func (r *runner) askInt(prompt string, defaultValue int) (int, error) {
	for {
		value, err := r.ask(prompt, strconv.Itoa(defaultValue))
		if err != nil {
			return 0, err
		}
		parsed, err := strconv.Atoi(strings.TrimSpace(value))
		if err == nil && parsed > 0 {
			return parsed, nil
		}
		r.printf("Please enter a positive number.\n")
	}
}

func (r *runner) askBool(prompt string, defaultValue bool) (bool, error) {
	suffix := "Y/n"
	if !defaultValue {
		suffix = "y/N"
	}
	for {
		r.printf("%s [%s]: ", prompt, suffix)
		line, err := r.readLine()
		if err != nil {
			return false, err
		}
		answer := strings.ToLower(strings.TrimSpace(line))
		if answer == "" {
			return defaultValue, nil
		}
		switch answer {
		case "y", "yes":
			return true, nil
		case "n", "no":
			return false, nil
		default:
			r.printf("Please answer y or n.\n")
		}
	}
}

func (r *runner) ask(prompt, defaultValue string) (string, error) {
	if defaultValue != "" {
		r.printf("%s [%s]: ", prompt, defaultValue)
	} else {
		r.printf("%s: ", prompt)
	}
	line, err := r.readLine()
	if err != nil {
		return "", err
	}
	line = strings.TrimSpace(line)
	if line == "" {
		return defaultValue, nil
	}
	return line, nil
}

func (r *runner) readLine() (string, error) {
	line, err := r.in.ReadString('\n')
	if errors.Is(err, io.EOF) && line != "" {
		return line, nil
	}
	if err != nil {
		return "", err
	}
	return line, nil
}

func (r *runner) printf(format string, args ...any) {
	fmt.Fprintf(r.out, format, args...)
}

func containsString(values []string, target string) bool {
	target = strings.TrimSpace(target)
	for _, value := range values {
		if strings.TrimSpace(value) == target {
			return true
		}
	}
	return false
}

func splitCSV(value string) []string {
	parts := strings.Split(value, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func discoverTelegramChatID(ctx context.Context, token string) (string, error) {
	endpoint := "https://api.telegram.org/bot" + strings.TrimSpace(token) + "/getUpdates"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return "", fmt.Errorf("telegram getUpdates returned HTTP %d", res.StatusCode)
	}
	var payload struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
		Result      []struct {
			Message struct {
				Chat struct {
					ID any `json:"id"`
				} `json:"chat"`
			} `json:"message"`
			ChannelPost struct {
				Chat struct {
					ID any `json:"id"`
				} `json:"chat"`
			} `json:"channel_post"`
		} `json:"result"`
	}
	if err := json.NewDecoder(res.Body).Decode(&payload); err != nil {
		return "", err
	}
	if !payload.OK {
		if payload.Description != "" {
			return "", errors.New(payload.Description)
		}
		return "", errors.New("telegram getUpdates failed")
	}
	for i := len(payload.Result) - 1; i >= 0; i-- {
		if id := jsonNumberString(payload.Result[i].Message.Chat.ID); id != "" {
			return id, nil
		}
		if id := jsonNumberString(payload.Result[i].ChannelPost.Chat.ID); id != "" {
			return id, nil
		}
	}
	return "", errors.New("no Telegram chat found; DM your bot, then rerun setup")
}

func jsonNumberString(value any) string {
	switch typed := value.(type) {
	case float64:
		return strconv.FormatInt(int64(typed), 10)
	case string:
		return strings.TrimSpace(typed)
	default:
		return ""
	}
}
