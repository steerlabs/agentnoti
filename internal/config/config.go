package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

const EnvConfigPath = "AGENTNOTI_CONFIG"

type File struct {
	Default      []string      `toml:"default,omitempty"`
	Destinations []Destination `toml:"destinations,omitempty"`
	Routes       []Route       `toml:"routes,omitempty"`
}

type Destination struct {
	Name         string            `toml:"name"`
	Provider     string            `toml:"provider"`
	URL          string            `toml:"url,omitempty"`
	To           []string          `toml:"to,omitempty"`
	BotToken     string            `toml:"bot_token,omitempty"`
	ChatID       string            `toml:"chat_id,omitempty"`
	WebhookID    string            `toml:"webhook_id,omitempty"`
	WebhookToken string            `toml:"webhook_token,omitempty"`
	APIURL       string            `toml:"api_url,omitempty"`
	Method       string            `toml:"method,omitempty"`
	Headers      map[string]string `toml:"headers,omitempty"`
	TimeoutMS    int               `toml:"timeout_ms,omitempty"`

	Host     string `toml:"host,omitempty"`
	Port     int    `toml:"port,omitempty"`
	Username string `toml:"username,omitempty"`
	Password string `toml:"password,omitempty"`
	From     string `toml:"from,omitempty"`
	Subject  string `toml:"subject,omitempty"`
	TLS      string `toml:"tls,omitempty"`

	CliPath string `toml:"cli_path,omitempty"`
	DBPath  string `toml:"db_path,omitempty"`
	Service string `toml:"service,omitempty"`
	Region  string `toml:"region,omitempty"`
}

type Route struct {
	Name string   `toml:"name"`
	To   []string `toml:"to,omitempty"`
}

func Load(path string) (File, string, error) {
	resolvedPath, err := ResolvePath(path)
	if err != nil {
		return File{}, "", err
	}

	raw, err := os.ReadFile(resolvedPath)
	if err != nil {
		return File{}, "", fmt.Errorf("read config %s: %w", resolvedPath, err)
	}

	var cfg File
	if err := toml.Unmarshal(raw, &cfg); err != nil {
		return File{}, "", fmt.Errorf("parse config %s: %w", resolvedPath, err)
	}
	if err := cfg.Validate(); err != nil {
		return File{}, "", err
	}
	return cfg, resolvedPath, nil
}

func LoadOrNewForWrite(path string) (File, string, bool, error) {
	resolvedPath, err := ResolveWritePath(path)
	if err != nil {
		return File{}, "", false, err
	}

	raw, err := os.ReadFile(resolvedPath)
	if errors.Is(err, os.ErrNotExist) {
		return File{}, resolvedPath, false, nil
	}
	if err != nil {
		return File{}, "", false, fmt.Errorf("read config %s: %w", resolvedPath, err)
	}

	var cfg File
	if err := toml.Unmarshal(raw, &cfg); err != nil {
		return File{}, "", false, fmt.Errorf("parse config %s: %w", resolvedPath, err)
	}
	if err := cfg.Validate(); err != nil {
		return File{}, "", false, err
	}
	return cfg, resolvedPath, true, nil
}

func ResolvePath(path string) (string, error) {
	if strings.TrimSpace(path) != "" {
		return ExpandPath(path), nil
	}
	if envPath := strings.TrimSpace(os.Getenv(EnvConfigPath)); envPath != "" {
		return ExpandPath(envPath), nil
	}

	for _, candidate := range DefaultSearchPaths() {
		if _, err := os.Stat(candidate); err == nil {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("config not found; create %s or set %s", DefaultPath(), EnvConfigPath)
}

func ResolveWritePath(path string) (string, error) {
	if strings.TrimSpace(path) != "" {
		return ExpandPath(path), nil
	}
	if envPath := strings.TrimSpace(os.Getenv(EnvConfigPath)); envPath != "" {
		return ExpandPath(envPath), nil
	}
	return DefaultPath(), nil
}

func DefaultPath() string {
	paths := DefaultSearchPaths()
	if len(paths) == 0 {
		return "agentnoti.toml"
	}
	return paths[0]
}

func DefaultSearchPaths() []string {
	var candidates []string
	if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
		candidates = append(candidates, filepath.Join(xdg, "agentnoti", "config.toml"))
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		candidates = append(candidates, filepath.Join(home, ".config", "agentnoti", "config.toml"))
	}
	candidates = append(candidates, "agentnoti.toml")
	return dedupeStrings(candidates)
}

func Save(path string, cfg File) error {
	if err := cfg.Validate(); err != nil {
		return err
	}
	resolved := ExpandPath(path)
	if strings.TrimSpace(resolved) == "" {
		return errors.New("config path is required")
	}
	raw, err := toml.Marshal(cfg)
	if err != nil {
		return err
	}
	if !strings.HasSuffix(string(raw), "\n") {
		raw = append(raw, '\n')
	}
	return writeAtomic(resolved, raw, 0600)
}

func writeAtomic(path string, raw []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".agentnoti-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func dedupeStrings(values []string) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}

func (f File) Validate() error {
	destinations := map[string]struct{}{}
	for i, destination := range f.Destinations {
		name := strings.TrimSpace(destination.Name)
		if name == "" {
			return fmt.Errorf("destinations[%d].name is required", i)
		}
		if _, exists := destinations[name]; exists {
			return fmt.Errorf("duplicate destination %q", name)
		}
		destinations[name] = struct{}{}
		if strings.TrimSpace(destination.Provider) == "" {
			return fmt.Errorf("destination %q provider is required", name)
		}
	}

	routes := map[string]struct{}{}
	for i, route := range f.Routes {
		name := strings.TrimSpace(route.Name)
		if name == "" {
			return fmt.Errorf("routes[%d].name is required", i)
		}
		if _, exists := destinations[name]; exists {
			return fmt.Errorf("route %q conflicts with a destination name", name)
		}
		if _, exists := routes[name]; exists {
			return fmt.Errorf("duplicate route %q", name)
		}
		if len(route.To) == 0 {
			return fmt.Errorf("route %q must include at least one destination", name)
		}
		routes[name] = struct{}{}
	}
	for _, name := range f.Default {
		if err := validateTargetName(name, destinations, routes); err != nil {
			return fmt.Errorf("default target %q: %w", name, err)
		}
	}
	for _, route := range f.Routes {
		for _, name := range route.To {
			if err := validateTargetName(name, destinations, routes); err != nil {
				return fmt.Errorf("route %q target %q: %w", route.Name, name, err)
			}
		}
	}
	if err := validateRouteCycles(f.Routes, routes); err != nil {
		return err
	}
	return nil
}

func (f *File) UpsertDestination(destination Destination) {
	name := strings.TrimSpace(destination.Name)
	for i := range f.Destinations {
		if strings.TrimSpace(f.Destinations[i].Name) == name {
			f.Destinations[i] = destination
			return
		}
	}
	f.Destinations = append(f.Destinations, destination)
}

func (f *File) SetDefault(name string) {
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	f.Default = []string{name}
}

func validateTargetName(name string, destinations map[string]struct{}, routes map[string]struct{}) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("target name cannot be empty")
	}
	if _, ok := destinations[name]; ok {
		return nil
	}
	if _, ok := routes[name]; ok {
		return nil
	}
	return errors.New("unknown destination or route")
}

func validateRouteCycles(routeList []Route, routeNames map[string]struct{}) error {
	routeByName := map[string]Route{}
	for _, route := range routeList {
		routeByName[strings.TrimSpace(route.Name)] = route
	}
	visiting := map[string]bool{}
	visited := map[string]bool{}
	var visit func(string) error
	visit = func(name string) error {
		name = strings.TrimSpace(name)
		if _, ok := routeNames[name]; !ok {
			return nil
		}
		if visiting[name] {
			return fmt.Errorf("route cycle detected at %q", name)
		}
		if visited[name] {
			return nil
		}
		visiting[name] = true
		for _, next := range routeByName[name].To {
			if err := visit(next); err != nil {
				return err
			}
		}
		visiting[name] = false
		visited[name] = true
		return nil
	}
	for name := range routeNames {
		if err := visit(name); err != nil {
			return err
		}
	}
	return nil
}

func (f File) ResolveTargets(targets []string) ([]Destination, error) {
	if len(targets) == 0 {
		targets = f.Default
	}
	if len(targets) == 0 {
		return nil, errors.New("no destination specified and config default is empty")
	}

	destinationByName := map[string]Destination{}
	for _, destination := range f.Destinations {
		destinationByName[strings.TrimSpace(destination.Name)] = destination
	}
	routeByName := map[string]Route{}
	for _, route := range f.Routes {
		routeByName[strings.TrimSpace(route.Name)] = route
	}

	var resolved []Destination
	seen := map[string]struct{}{}
	expanding := map[string]struct{}{}
	var expand func(string) error
	expand = func(rawName string) error {
		name := strings.TrimSpace(rawName)
		if name == "" {
			return errors.New("destination name cannot be empty")
		}
		if destination, ok := destinationByName[name]; ok {
			if _, exists := seen[name]; exists {
				return nil
			}
			seen[name] = struct{}{}
			withSecrets, err := destination.ResolveSecrets()
			if err != nil {
				return err
			}
			resolved = append(resolved, withSecrets)
			return nil
		}
		route, ok := routeByName[name]
		if !ok {
			return fmt.Errorf("unknown destination or route %q", name)
		}
		if _, active := expanding[name]; active {
			return fmt.Errorf("route cycle detected at %q", name)
		}
		expanding[name] = struct{}{}
		defer delete(expanding, name)
		for _, next := range route.To {
			if err := expand(next); err != nil {
				return err
			}
		}
		return nil
	}

	for _, target := range targets {
		if err := expand(target); err != nil {
			return nil, err
		}
	}
	return resolved, nil
}

func (d Destination) ResolveSecrets() (Destination, error) {
	var err error
	out := d
	out.URL, err = ResolveValue(d.URL)
	if err != nil {
		return Destination{}, fmt.Errorf("destination %q url: %w", d.Name, err)
	}
	out.BotToken, err = ResolveValue(d.BotToken)
	if err != nil {
		return Destination{}, fmt.Errorf("destination %q bot_token: %w", d.Name, err)
	}
	out.ChatID, err = ResolveValue(d.ChatID)
	if err != nil {
		return Destination{}, fmt.Errorf("destination %q chat_id: %w", d.Name, err)
	}
	out.WebhookID, err = ResolveValue(d.WebhookID)
	if err != nil {
		return Destination{}, fmt.Errorf("destination %q webhook_id: %w", d.Name, err)
	}
	out.WebhookToken, err = ResolveValue(d.WebhookToken)
	if err != nil {
		return Destination{}, fmt.Errorf("destination %q webhook_token: %w", d.Name, err)
	}
	out.APIURL, err = ResolveValue(d.APIURL)
	if err != nil {
		return Destination{}, fmt.Errorf("destination %q api_url: %w", d.Name, err)
	}
	out.Username, err = ResolveValue(d.Username)
	if err != nil {
		return Destination{}, fmt.Errorf("destination %q username: %w", d.Name, err)
	}
	out.Password, err = ResolveValue(d.Password)
	if err != nil {
		return Destination{}, fmt.Errorf("destination %q password: %w", d.Name, err)
	}
	out.Headers = make(map[string]string, len(d.Headers))
	for key, value := range d.Headers {
		resolved, err := ResolveValue(value)
		if err != nil {
			return Destination{}, fmt.Errorf("destination %q header %q: %w", d.Name, key, err)
		}
		out.Headers[key] = resolved
	}
	return out, nil
}

func SecretPath(configPath, name string) string {
	baseDir := filepath.Dir(ExpandPath(configPath))
	return filepath.Join(baseDir, "secrets", sanitizeFilePart(name))
}

func WriteSecret(path, value string) error {
	value = strings.TrimSpace(value)
	if value == "" {
		return errors.New("secret value is empty")
	}
	return writeAtomic(ExpandPath(path), []byte(value+"\n"), 0600)
}

func ResolveValue(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil
	}
	switch {
	case strings.HasPrefix(value, "env:"):
		name := strings.TrimSpace(strings.TrimPrefix(value, "env:"))
		if name == "" {
			return "", errors.New("empty env reference")
		}
		resolved := strings.TrimSpace(os.Getenv(name))
		if resolved == "" {
			return "", fmt.Errorf("environment variable %s is empty or unset", name)
		}
		return resolved, nil
	case strings.HasPrefix(value, "file:"):
		path := strings.TrimSpace(strings.TrimPrefix(value, "file:"))
		if path == "" {
			return "", errors.New("empty file reference")
		}
		raw, err := os.ReadFile(expandHome(path))
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(string(raw)), nil
	default:
		return value, nil
	}
}

func ExpandPath(path string) string {
	if path == "~" {
		if home, err := os.UserHomeDir(); err == nil {
			return home
		}
		return path
	}
	if strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, strings.TrimPrefix(path, "~/"))
		}
	}
	return path
}

func expandHome(path string) string {
	return ExpandPath(path)
}

func sanitizeFilePart(value string) string {
	value = strings.TrimSpace(strings.ToLower(value))
	if value == "" {
		return "secret"
	}
	var b strings.Builder
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z':
			b.WriteRune(r)
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '-' || r == '_' || r == '.':
			b.WriteRune(r)
		default:
			b.WriteRune('-')
		}
	}
	out := strings.Trim(b.String(), "-.")
	if out == "" {
		return "secret"
	}
	return out
}
