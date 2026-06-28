package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	yaml "go.yaml.in/yaml/v4"
)

// Config is GitYard's own configuration. It is deliberately INDEPENDENT of Shoka's
// internal/config: GitYard owns this struct and translates it into the per-package
// Config types of the inherited Shoka core (the same pattern cmd/shoka uses — a
// unified file decoded here, then mapped onto pkg/auth, pkg/authapi, pkg/oauth, …).
// Step 1 carries only the fields needed to boot the core; Git-hosting / PR fields
// are added by later steps.
type Config struct {
	Server     ServerConfig     `yaml:"server"`
	Storage    StorageConfig    `yaml:"storage"`
	Identity   IdentityConfig   `yaml:"identity"`
	AgentSpawn AgentSpawnConfig `yaml:"agent_spawn"`
}

type ServerConfig struct {
	HTTP           HTTPConfig           `yaml:"http"`
	SSH            SSHConfig            `yaml:"ssh"`
	MCP            MCPConfig            `yaml:"mcp"`
	Auth           AuthConfig           `yaml:"auth"`
	Log            LogConfig            `yaml:"log"`
	Debug          DebugConfig          `yaml:"debug"`
	IntegrityCheck IntegrityCheckConfig `yaml:"integrity_check"`
}

type IntegrityCheckConfig struct {
	Enabled  *bool    `yaml:"enabled"`
	Interval Duration `yaml:"interval"`
}

func (c IntegrityCheckConfig) IsEnabled() bool {
	return c.Enabled == nil || *c.Enabled
}

func (c IntegrityCheckConfig) IntervalDuration() time.Duration {
	return c.Interval.Or(60 * time.Second)
}

type SSHConfig struct {
	Listen      string `yaml:"listen"`
	HostKeyPath string `yaml:"host_key_path"`
	ExternalURL string `yaml:"external_url"`
}

type HTTPConfig struct {
	Listen          string   `yaml:"listen"`
	ExternalURL     string   `yaml:"external_url"`
	TrustedNetworks []string `yaml:"trusted_networks"`
	TrustedProxies  []string `yaml:"trusted_proxies"`
}

type MCPConfig struct {
	Plain MCPPlainConfig `yaml:"plain"`
	OAuth MCPOAuthConfig `yaml:"oauth"`
}

// MCPPlainConfig is the plain (internal) MCP transport. bearer_auth off means
// unauthenticated — loopback/internal use only.
type MCPPlainConfig struct {
	Listen      string `yaml:"listen"`
	ExternalURL string `yaml:"external_url"`
	BearerAuth  bool   `yaml:"bearer_auth"`
}

// MCPOAuthConfig is the OAuth (external) MCP transport. Its PRESENCE (a non-empty
// listen) is what enables the OAuth authorization server, the same way Shoka does.
type MCPOAuthConfig struct {
	Listen           string `yaml:"listen"`
	ExternalURL      string `yaml:"external_url"`
	RegistrationMode string `yaml:"registration_mode"`
}

type AuthConfig struct {
	// Enabled + Tokens are the static-bearer policy for the Web routes (the gate the
	// Web UI was always built on); AllowedOrigins is the WebSocket origin allowlist.
	Enabled        bool        `yaml:"enabled"`
	Tokens         []string    `yaml:"tokens"`
	AllowedOrigins []string    `yaml:"allowed_origins"`
	Users          UsersConfig `yaml:"users"`
}

type UsersConfig struct {
	SessionTTL         Duration `yaml:"session_ttl"`
	AllowFirstRunAdmin *bool    `yaml:"allow_first_run_admin"`
	// TOTPEncryptionKey is an optional base64 32-byte key. When empty, a key is
	// generated and persisted under storage.base_dir/userstore.key on first run.
	TOTPEncryptionKey string `yaml:"totp_encryption_key"`
}

func (u UsersConfig) FirstRunAdminAllowed() bool {
	// Default: allow first-run admin bootstrap (so an empty deployment is usable).
	return u.AllowFirstRunAdmin == nil || *u.AllowFirstRunAdmin
}

type StorageConfig struct {
	BaseDir string `yaml:"base_dir"`
}

// IdentityConfig is the single operator principal bound onto issued OAuth tokens
// (the same provisional single-user identity Shoka stamps).
type IdentityConfig struct {
	User UserIdentity `yaml:"user"`
}

type UserIdentity struct {
	Name  string `yaml:"name"`
	Email string `yaml:"email"`
}

// LogConfig configures structured server logging. Matches Shoka's server.log.* keys.
type LogConfig struct {
	Level  string        `yaml:"level"`
	Format string        `yaml:"format"`
	Output string        `yaml:"output"`
	File   LogFileConfig `yaml:"file"`
}

// LogFileConfig configures the bounded file log destination (lumberjack-backed).
type LogFileConfig struct {
	Path       string `yaml:"path"`
	MaxSizeMB  int    `yaml:"max_size_mb"`
	MaxBackups int    `yaml:"max_backups"`
	MaxAgeDays int    `yaml:"max_age_days"`
	Compress   bool   `yaml:"compress"`
	RotateDaily *bool `yaml:"rotate_daily"`
}

// RotateDailyEnabled returns the effective rotate_daily value (default true).
func (f LogFileConfig) RotateDailyEnabled() bool {
	return f.RotateDaily == nil || *f.RotateDaily
}

// DebugConfig gates verbose, operator-only diagnostics. Matches Shoka's server.debug.*.
type DebugConfig struct {
	DumpHTTP bool `yaml:"dump_http"`
}

// AgentSpawnConfig configures the agent spawn engine.
type AgentSpawnConfig struct {
	Enabled         *bool    `yaml:"enabled"`
	ConfigRoot      string   `yaml:"config_root"`
	DefaultTimeout  Duration `yaml:"default_timeout"`
	ActivityTimeout Duration `yaml:"activity_timeout"`
	RetainWorkdir   bool     `yaml:"retain_workdir"`
}

func (a AgentSpawnConfig) IsEnabled() bool {
	return a.Enabled == nil || *a.Enabled
}

func (a AgentSpawnConfig) TimeoutDuration() time.Duration {
	return a.DefaultTimeout.Or(30 * time.Minute)
}

func (a AgentSpawnConfig) ActivityTimeoutDuration() time.Duration {
	return a.ActivityTimeout.Or(5 * time.Minute)
}

func (a AgentSpawnConfig) EffectiveConfigRoot(baseDir string) string {
	if a.ConfigRoot != "" {
		return a.ConfigRoot
	}
	return filepath.Join(baseDir, "agents")
}

// Duration is a YAML-friendly time.Duration that accepts Go duration strings
// ("1h", "720h", "5m").
type Duration time.Duration

func (d *Duration) UnmarshalYAML(node *yaml.Node) error {
	var s string
	if err := node.Decode(&s); err != nil {
		return err
	}
	if s == "" {
		*d = 0
		return nil
	}
	parsed, err := time.ParseDuration(s)
	if err != nil {
		return fmt.Errorf("invalid duration %q: %w", s, err)
	}
	*d = Duration(parsed)
	return nil
}

// Std returns the value as a time.Duration.
func (d Duration) Std() time.Duration { return time.Duration(d) }

// Or returns the duration, or fallback when it is zero/unset.
func (d Duration) Or(fallback time.Duration) time.Duration {
	if d == 0 {
		return fallback
	}
	return time.Duration(d)
}

// RegistrationModeOrDefault returns the effective registration posture, mapping an
// empty value to "cimd" (matching Shoka's default).
func (o MCPOAuthConfig) RegistrationModeOrDefault() string {
	if o.RegistrationMode == "" {
		return "cimd"
	}
	return o.RegistrationMode
}

// OAuthEnabled reports whether the OAuth MCP transport (and thus the authorization
// server) is active — keyed on the presence of its listen address, as in Shoka.
func (c *Config) OAuthEnabled() bool { return c.Server.MCP.OAuth.Listen != "" }

// Load reads and validates the YAML config at path.
func Load(path string) (*Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var cfg Config
	dec := yaml.NewDecoder(strings.NewReader(string(raw)))
	dec.KnownFields(true) // strict: reject unknown/misplaced keys (Shoka's stance)
	if err := dec.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("decode %s: %w", path, err)
	}
	if err := cfg.normalize(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func (c *Config) normalize() error {
	base, err := expandTilde(c.Storage.BaseDir)
	if err != nil {
		return err
	}
	c.Storage.BaseDir = base
	if c.Storage.BaseDir == "" {
		return fmt.Errorf("storage.base_dir is required")
	}
	if c.Server.HTTP.Listen == "" {
		return fmt.Errorf("server.http.listen is required")
	}
	if c.Server.MCP.Plain.Listen == "" && c.Server.MCP.OAuth.Listen == "" {
		return fmt.Errorf("at least one MCP transport must be configured (server.mcp.plain.listen or server.mcp.oauth.listen)")
	}
	switch c.Server.Log.Level {
	case "", "error", "warn", "info", "debug":
	default:
		return fmt.Errorf("server.log.level must be one of error|warn|info|debug, got %q", c.Server.Log.Level)
	}
	switch c.Server.Log.Format {
	case "", "text", "json":
	default:
		return fmt.Errorf("server.log.format must be one of text|json, got %q", c.Server.Log.Format)
	}
	switch c.Server.Log.Output {
	case "", "stderr":
	case "file":
		if c.Server.Log.File.Path == "" {
			return fmt.Errorf("server.log.file.path is required when server.log.output is \"file\"")
		}
	default:
		return fmt.Errorf("server.log.output must be one of stderr|file, got %q", c.Server.Log.Output)
	}
	switch c.Server.MCP.OAuth.RegistrationMode {
	case "", "cimd", "dcr", "confidential":
	default:
		return fmt.Errorf("server.mcp.oauth.registration_mode must be one of cimd|dcr|confidential, got %q", c.Server.MCP.OAuth.RegistrationMode)
	}
	return nil
}

// expandTilde expands a leading ~/ to the user's home directory.
func expandTilde(p string) (string, error) {
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("cannot resolve home directory for %q: %w", p, err)
		}
		if p == "~" {
			return home, nil
		}
		return filepath.Join(home, p[2:]), nil
	}
	return p, nil
}
