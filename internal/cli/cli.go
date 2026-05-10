package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/steerlabs/agentnoti/internal/backend"
	"github.com/steerlabs/agentnoti/internal/config"
	"github.com/steerlabs/agentnoti/internal/providers"
	"github.com/steerlabs/agentnoti/internal/schema"
	"github.com/steerlabs/agentnoti/internal/setup"
	"github.com/steerlabs/agentnoti/pkg/protocol"
)

func Run(ctx context.Context, args []string, stdin io.Reader, stdout io.Writer, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		fmt.Fprint(stdout, usage())
		return 0
	}

	switch args[0] {
	case "send":
		return runSend(ctx, args[1:], stdin, stdout)
	case "test":
		return runTest(ctx, args[1:], stdout)
	case "config":
		return runConfig(args[1:], stdout)
	case "setup":
		return runSetup(ctx, args[1:], stdin, stdout, stderr)
	case "status":
		return runStatus(ctx, args[1:], stdout, stderr)
	default:
		writeJSON(stdout, protocol.ErrorResult(fmt.Errorf("unknown command %q", args[0])))
		return 1
	}
}

func runSetup(ctx context.Context, args []string, stdin io.Reader, stdout io.Writer, stderr io.Writer) int {
	fs := flag.NewFlagSet("setup", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var configPath string
	fs.StringVar(&configPath, "config", "", "config path")
	if err := fs.Parse(args); err != nil {
		fmt.Fprintf(stderr, "error: %s\n", err)
		return 1
	}
	if fs.NArg() > 1 {
		fmt.Fprintf(stderr, "error: setup accepts at most one provider\n")
		return 1
	}
	provider := ""
	if fs.NArg() == 1 {
		provider = fs.Arg(0)
	}
	err := setup.Run(ctx, setup.Options{
		ConfigPath: configPath,
		Provider:   provider,
		Stdin:      stdin,
		Stdout:     stdout,
		Stderr:     stderr,
	})
	if err != nil {
		fmt.Fprintf(stderr, "error: %s\n", err)
		return 1
	}
	return 0
}

func runStatus(ctx context.Context, args []string, stdout io.Writer, stderr io.Writer) int {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var options backend.Options
	var configPath string
	fs.StringVar(&configPath, "config", "", "config path")
	addBackendFlags(fs, &options)
	if err := fs.Parse(args); err != nil {
		fmt.Fprintf(stderr, "error: %s\n", err)
		return 1
	}
	if fs.NArg() != 0 {
		fmt.Fprintf(stderr, "error: status accepts no positional arguments\n")
		return 1
	}
	options.ConfigPath = configPath
	selection, err := backend.Select(options)
	if err != nil {
		fmt.Fprintf(stderr, "error: %s\n", err)
		return 1
	}
	if selection.Mode == backend.ModeRemote {
		status, err := selection.Remote.Status(ctx)
		if err != nil {
			fmt.Fprintf(stderr, "error: %s\n", err)
			return 1
		}
		printRemoteStatus(stdout, selection.Remote.BaseURL(), status)
		if !status.OK {
			return 1
		}
		return 0
	}
	err = setup.Status(ctx, setup.Options{
		ConfigPath: configPath,
		Stdout:     stdout,
		Stderr:     stderr,
	})
	if err != nil {
		if errors.Is(err, setup.ErrStatusFailed) {
			return 1
		}
		fmt.Fprintf(stderr, "error: %s\n", err)
		return 1
	}
	return 0
}

func runSend(ctx context.Context, args []string, stdin io.Reader, stdout io.Writer) int {
	fs := flag.NewFlagSet("send", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var configPath, jsonInput, filePath, plainInput, toInput string
	var options backend.Options
	fs.StringVar(&configPath, "config", "", "config path")
	fs.StringVar(&jsonInput, "json", "", "notification JSON")
	fs.StringVar(&filePath, "file", "", "notification JSON file")
	fs.StringVar(&plainInput, "plain", "", "plain notification text")
	fs.StringVar(&toInput, "to", "", "comma-separated destination names")
	addBackendFlags(fs, &options)
	if err := fs.Parse(args); err != nil {
		return writeResult(stdout, errorResult(err))
	}

	req, err := readRequest(fs.Args(), stdin, jsonInput, filePath, plainInput, toInput)
	if err != nil {
		return writeResult(stdout, errorResult(err))
	}

	options.ConfigPath = configPath
	selection, err := backend.Select(options)
	if err != nil {
		return writeResult(stdout, errorResult(err))
	}
	return writeResult(stdout, sendWithSelection(ctx, selection, req))
}

func runTest(ctx context.Context, args []string, stdout io.Writer) int {
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var configPath, toInput, plainInput string
	var options backend.Options
	fs.StringVar(&configPath, "config", "", "config path")
	fs.StringVar(&toInput, "to", "", "comma-separated destination names")
	fs.StringVar(&plainInput, "plain", "agentnoti test notification", "plain notification text")
	addBackendFlags(fs, &options)
	if err := fs.Parse(args); err != nil {
		return writeResult(stdout, errorResult(err))
	}
	req := schema.NotificationRequest{To: splitCSV(toInput), Plain: plainInput}
	if err := req.Validate(); err != nil {
		return writeResult(stdout, errorResult(err))
	}
	options.ConfigPath = configPath
	selection, err := backend.Select(options)
	if err != nil {
		return writeResult(stdout, errorResult(err))
	}
	return writeResult(stdout, sendWithSelection(ctx, selection, req))
}

func runConfig(args []string, stdout io.Writer) int {
	if len(args) == 0 {
		return writeResult(stdout, errorResult(errors.New(`usage: agentnoti config path|check [--config path]`)))
	}
	switch args[0] {
	case "path":
		return runConfigPath(args[1:], stdout)
	case "check":
		return runConfigCheck(args[1:], stdout)
	default:
		return writeResult(stdout, errorResult(fmt.Errorf("unknown config command %q", args[0])))
	}
}

func runConfigPath(args []string, stdout io.Writer) int {
	fs := flag.NewFlagSet("config path", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var configPath string
	fs.StringVar(&configPath, "config", "", "config path")
	if err := fs.Parse(args); err != nil {
		return writeResult(stdout, errorResult(err))
	}
	resolved, err := config.ResolvePath(configPath)
	exists := err == nil
	if !exists && strings.TrimSpace(configPath) == "" {
		resolved = config.DefaultPath()
	}
	response := map[string]any{
		"ok":           true,
		"path":         resolved,
		"exists":       exists,
		"env":          config.EnvConfigPath,
		"search_paths": config.DefaultSearchPaths(),
	}
	writeJSON(stdout, response)
	return 0
}

func runConfigCheck(args []string, stdout io.Writer) int {
	if len(args) > 0 && args[0] == "check" {
		args = args[1:]
	}
	fs := flag.NewFlagSet("config check", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var configPath string
	fs.StringVar(&configPath, "config", "", "config path")
	if err := fs.Parse(args); err != nil {
		return writeResult(stdout, errorResult(err))
	}
	cfg, path, err := config.Load(configPath)
	if err != nil {
		return writeResult(stdout, errorResult(err))
	}
	registry := providers.DefaultRegistry()
	for _, destination := range cfg.Destinations {
		resolved, err := destination.ResolveSecrets()
		if err != nil {
			return writeResult(stdout, errorResult(err))
		}
		provider, err := registry.Get(resolved.Provider)
		if err != nil {
			return writeResult(stdout, errorResult(err))
		}
		if err := provider.Validate(resolved); err != nil {
			return writeResult(stdout, errorResult(err))
		}
	}
	response := map[string]any{
		"ok":           true,
		"path":         path,
		"default":      cfg.Default,
		"destinations": len(cfg.Destinations),
		"routes":       len(cfg.Routes),
	}
	writeJSON(stdout, response)
	return 0
}

func readRequest(positional []string, stdin io.Reader, jsonInput, filePath, plainInput, toInput string) (schema.NotificationRequest, error) {
	if len(positional) > 1 {
		return schema.NotificationRequest{}, errors.New("send accepts at most one positional request")
	}
	sources := 0
	for _, value := range []string{jsonInput, filePath, plainInput} {
		if strings.TrimSpace(value) != "" {
			sources++
		}
	}
	if len(positional) > 0 {
		sources++
	}
	if sources != 1 {
		return schema.NotificationRequest{}, errors.New(`provide exactly one request source: --json, --file, --plain, "-", or positional JSON`)
	}

	switch {
	case strings.TrimSpace(jsonInput) != "":
		return schema.DecodeNotificationRequest([]byte(jsonInput))
	case strings.TrimSpace(filePath) != "":
		raw, err := os.ReadFile(filePath)
		if err != nil {
			return schema.NotificationRequest{}, err
		}
		return schema.DecodeNotificationRequest(raw)
	case strings.TrimSpace(plainInput) != "":
		req := schema.NotificationRequest{To: splitCSV(toInput), Plain: plainInput}
		return req, req.Validate()
	default:
		arg := positional[0]
		if arg == "-" {
			raw, err := io.ReadAll(stdin)
			if err != nil {
				return schema.NotificationRequest{}, err
			}
			return schema.DecodeNotificationRequest(raw)
		}
		return schema.DecodeNotificationRequest([]byte(arg))
	}
}

func sendWithSelection(ctx context.Context, selection backend.Selection, req protocol.NotificationRequest) protocol.Result {
	switch selection.Mode {
	case backend.ModeLocal:
		return selection.Local.Send(ctx, req)
	case backend.ModeRemote:
		return selection.Remote.Send(ctx, req)
	default:
		return protocol.ErrorResult(fmt.Errorf("unsupported agentnoti mode %q", selection.Mode))
	}
}

func addBackendFlags(fs *flag.FlagSet, options *backend.Options) {
	fs.StringVar(&options.Mode, "mode", "", "delivery mode: auto, local, remote, or cloud")
	fs.StringVar(&options.RemoteURL, "remote-url", "", "remote agentnoti API base URL")
	fs.StringVar(&options.Token, "token", "", "remote bearer token")
	fs.StringVar(&options.ContextJSON, "context-json", "", "remote context JSON object")
	fs.IntVar(&options.TimeoutMS, "timeout-ms", 0, "remote request timeout in milliseconds")
}

func printRemoteStatus(stdout io.Writer, remoteURL string, status protocol.StatusResult) {
	if status.Service == "" {
		fmt.Fprintf(stdout, "Remote: %s\n", remoteURL)
	} else {
		fmt.Fprintf(stdout, "Remote: %s (%s)\n", remoteURL, status.Service)
	}
	if len(status.Default) > 0 {
		fmt.Fprintf(stdout, "Default: %s\n", strings.Join(status.Default, ", "))
	} else {
		fmt.Fprintf(stdout, "Default: none\n")
	}
	if status.Error != "" {
		fmt.Fprintf(stdout, "Status: error - %s\n", status.Error)
	} else if status.OK {
		fmt.Fprintf(stdout, "Status: ok\n")
	} else {
		fmt.Fprintf(stdout, "Status: error\n")
	}
	if len(status.Destinations) > 0 {
		fmt.Fprintf(stdout, "\nDestinations:\n")
		for _, destination := range status.Destinations {
			state := destination.Status
			if state == "" {
				state = "unknown"
			}
			if destination.Detail == "" {
				fmt.Fprintf(stdout, "- %s (%s): %s\n", destination.Name, destination.Provider, state)
			} else {
				fmt.Fprintf(stdout, "- %s (%s): %s - %s\n", destination.Name, destination.Provider, state, destination.Detail)
			}
		}
	}
	if len(status.Routes) > 0 {
		fmt.Fprintf(stdout, "\nRoutes:\n")
		for _, route := range status.Routes {
			fmt.Fprintf(stdout, "- %s -> %s\n", route.Name, strings.Join(route.To, ", "))
		}
	}
}

func writeResult(stdout io.Writer, result protocol.Result) int {
	writeJSON(stdout, result)
	if result.OK {
		return 0
	}
	return 1
}

func errorResult(err error) protocol.Result {
	return protocol.Result{
		OK:     false,
		Sent:   []protocol.Sent{},
		Failed: []protocol.Failure{},
		Error:  err.Error(),
	}
}

func writeJSON(stdout io.Writer, value any) {
	encoder := json.NewEncoder(stdout)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(value)
}

func splitCSV(value string) []string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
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

func usage() string {
	return strings.TrimLeft(`
agentnoti sends local-first notifications for AI agents.

Usage:
  agentnoti send --json '{"plain":"Task complete."}'
  agentnoti send --file payload.json
  agentnoti send -
  agentnoti send --plain "Task complete." --to work
  AGENTNOTI_MODE=remote AGENTNOTI_REMOTE_URL=https://example.com/agentnoti AGENTNOTI_TOKEN=... agentnoti send --plain "Task complete."
  agentnoti test --to work
  agentnoti setup
  agentnoti setup email
  agentnoti setup imessage
  agentnoti setup macos
  agentnoti status
  agentnoti config path
  agentnoti config check

Canonical request JSON:
  {"to":["default"],"plain":"Message text"}
`, "\n")
}
