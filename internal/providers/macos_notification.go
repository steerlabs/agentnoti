package providers

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strings"

	"github.com/steerlabs/agentnoti/internal/config"
)

const macOSNotificationTextLimit = 4096

type MacOSNotification struct{}

func (MacOSNotification) ID() string { return "macos.notification" }

func (p MacOSNotification) Validate(destination config.Destination) error {
	if runtime.GOOS != "darwin" {
		return fmt.Errorf("%s destination %q requires macOS", p.ID(), destination.Name)
	}
	if _, err := exec.LookPath("osascript"); err != nil {
		return fmt.Errorf("%s destination %q requires osascript", p.ID(), destination.Name)
	}
	return nil
}

func (p MacOSNotification) Send(ctx context.Context, destination config.Destination, plain string) (Receipt, error) {
	if err := p.Validate(destination); err != nil {
		return Receipt{}, err
	}

	ctx, cancel := context.WithTimeout(ctx, timeoutFor(destination))
	defer cancel()

	for _, chunk := range chunkText(plain, macOSNotificationTextLimit) {
		cmd := exec.CommandContext(ctx, "osascript", macOSNotificationArgs(chunk)...)
		if raw, err := cmd.CombinedOutput(); err != nil {
			if ctx.Err() != nil {
				return Receipt{}, ctx.Err()
			}
			detail := strings.TrimSpace(string(raw))
			if detail == "" {
				return Receipt{}, err
			}
			return Receipt{}, errors.New(detail)
		}
	}
	return Receipt{Provider: p.ID()}, nil
}

func macOSNotificationArgs(text string) []string {
	lines := []string{
		`on run argv`,
		`set notificationText to item 1 of argv`,
		`display notification notificationText with title "agentnoti"`,
		`end run`,
	}
	args := make([]string, 0, len(lines)*2+2)
	for _, line := range lines {
		args = append(args, "-e", line)
	}
	args = append(args, "--", text)
	return args
}
