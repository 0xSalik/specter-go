package config

import (
	"fmt"
	"strings"

	"github.com/spf13/viper"
)

// Config holds all runtime configuration for Specter. Values are loaded from
// environment variables (12-factor) with optional .env support via viper.
type Config struct {
	DiscordToken          string
	DiscordClientID       string
	DiscordClientSecret   string
	DiscordRedirectURI    string
	DatabaseURL           string
	DatabaseMaxConns      int // pgx pool size; lower it on low-memory hosts
	DashboardPort         int
	DashboardSessionKey   string
	YTDLPPath             string // used by the media-download commands (not music)
	YTDLPCOOKIESFile      string // optional cookies.txt for yt-dlp (YouTube bot-checks datacenter IPs without it)
	LogLevel              string
	Environment           string
	DevGuildID            string // optional: register commands to this guild for instant updates
	GuildJoinLogChannelID string // optional: channel where bot server joins/leaves are logged

	// Lavalink (music backend).
	//
	// MusicEnabled=false completely disables the music module: the bot does
	// not dial Lavalink, music slash commands are not registered with
	// Discord, and the dashboard music player routes are not mounted. This
	// is the supported way to run Specter on a low-memory host (e.g. 1 GB):
	// the Lavalink JVM (typically ~1 GB heap) never starts.
	MusicEnabled     bool
	LavalinkAddress  string // host:port of the Lavalink node
	LavalinkPassword string
	LavalinkSecure   bool // true for wss/https
}

// Load reads configuration from the environment and an optional .env file.
// It returns an error if any required value is missing so the process can fail
// fast at startup rather than at first use.
func Load() (*Config, error) {
	v := viper.New()

	v.SetConfigFile(".env")
	v.SetConfigType("env")
	// Missing .env is not fatal; environment variables take precedence.
	_ = v.ReadInConfig()

	v.AutomaticEnv()
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))

	v.SetDefault("DASHBOARD_PORT", 8080)
	v.SetDefault("DISCORD_REDIRECT_URI", "http://localhost:8080/auth/callback")
	v.SetDefault("YTDLP_PATH", "yt-dlp")
	v.SetDefault("YTDLP_COOKIES_FILE", "")
	v.SetDefault("LOG_LEVEL", "info")
	v.SetDefault("ENVIRONMENT", "production")
	v.SetDefault("DATABASE_MAX_CONNS", 10)
	v.SetDefault("LAVALINK_ADDRESS", "localhost:2333")
	v.SetDefault("LAVALINK_PASSWORD", "youshallnotpass")
	v.SetDefault("LAVALINK_SECURE", false)
	// Music is ON by default for backwards compatibility with existing
	// deployments. Set MUSIC_ENABLED=false to shut the module off entirely.
	v.SetDefault("MUSIC_ENABLED", true)

	musicEnabled, err := parseBoolEnv("MUSIC_ENABLED", v.GetString("MUSIC_ENABLED"), true)
	if err != nil {
		return nil, err
	}

	cfg := &Config{
		DiscordToken:          v.GetString("DISCORD_TOKEN"),
		DiscordClientID:       v.GetString("DISCORD_CLIENT_ID"),
		DiscordClientSecret:   v.GetString("DISCORD_CLIENT_SECRET"),
		DiscordRedirectURI:    v.GetString("DISCORD_REDIRECT_URI"),
		DatabaseURL:           v.GetString("DATABASE_URL"),
		DatabaseMaxConns:      v.GetInt("DATABASE_MAX_CONNS"),
		DashboardPort:         v.GetInt("DASHBOARD_PORT"),
		DashboardSessionKey:   v.GetString("DASHBOARD_SESSION_SECRET"),
		YTDLPPath:             v.GetString("YTDLP_PATH"),
		YTDLPCOOKIESFile:      v.GetString("YTDLP_COOKIES_FILE"),
		LogLevel:              v.GetString("LOG_LEVEL"),
		Environment:           v.GetString("ENVIRONMENT"),
		DevGuildID:            v.GetString("DEV_GUILD_ID"),
		GuildJoinLogChannelID: v.GetString("GUILD_JOIN_LOG_CHANNEL_ID"),
		MusicEnabled:          musicEnabled,
		LavalinkAddress:       v.GetString("LAVALINK_ADDRESS"),
		LavalinkPassword:      v.GetString("LAVALINK_PASSWORD"),
		LavalinkSecure:        v.GetBool("LAVALINK_SECURE"),
	}

	if err := cfg.validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

func (c *Config) validate() error {
	var missing []string
	if c.DiscordToken == "" {
		missing = append(missing, "DISCORD_TOKEN")
	}
	if c.DatabaseURL == "" {
		missing = append(missing, "DATABASE_URL")
	}
	if len(missing) > 0 {
		return fmt.Errorf("missing required configuration: %s", strings.Join(missing, ", "))
	}
	if c.DatabaseMaxConns < 1 || c.DatabaseMaxConns > 100 {
		return fmt.Errorf("DATABASE_MAX_CONNS must be between 1 and 100, got %d", c.DatabaseMaxConns)
	}
	if c.DashboardSessionKey != "" && len(c.DashboardSessionKey) < 32 {
		return fmt.Errorf("DASHBOARD_SESSION_SECRET must be at least 32 characters")
	}
	return nil
}

// parseBoolEnv parses a boolean env value strictly, so a typo such as
// MUSIC_ENABLED=flase fails fast at startup instead of silently enabling the
// (memory-hungry) music module on a host that cannot afford it. An empty
// value falls back to def (the value is unset).
func parseBoolEnv(name, raw string, def bool) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "":
		return def, nil
	case "true", "1", "yes", "on":
		return true, nil
	case "false", "0", "no", "off":
		return false, nil
	default:
		return false, fmt.Errorf("%s must be a boolean (true/false, 1/0, yes/no, on/off), got %q", name, raw)
	}
}

// IsDevelopment reports whether the bot runs in a development environment.
func (c *Config) IsDevelopment() bool {
	return strings.EqualFold(c.Environment, "development") || strings.EqualFold(c.Environment, "dev")
}
