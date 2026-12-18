package config_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/0xSalik/specter/internal/config"
)

// loadWithMusic sets the minimal required env plus MUSIC_ENABLED=raw and loads.
func loadWithMusic(t *testing.T, raw string) (*config.Config, error) {
	t.Helper()
	t.Setenv("DISCORD_TOKEN", "test-token")
	t.Setenv("DATABASE_URL", "postgres://specter:specter@localhost:5432/specter?sslmode=disable")
	t.Setenv("MUSIC_ENABLED", raw)
	return config.Load()
}

func TestMusicEnabledDefaultsTrue(t *testing.T) {
	cfg, err := loadWithMusic(t, "")
	require.NoError(t, err)
	assert.True(t, cfg.MusicEnabled, "unset/empty MUSIC_ENABLED must default to enabled (backwards compatible)")
}

func TestMusicEnabledFalseValues(t *testing.T) {
	for _, raw := range []string{"false", "False", "FALSE", "0", "no", "off"} {
		cfg, err := loadWithMusic(t, raw)
		require.NoError(t, err, "value %q", raw)
		assert.False(t, cfg.MusicEnabled, "value %q", raw)
	}
}

func TestMusicEnabledTrueValues(t *testing.T) {
	for _, raw := range []string{"true", "True", "1", "yes", "on"} {
		cfg, err := loadWithMusic(t, raw)
		require.NoError(t, err, "value %q", raw)
		assert.True(t, cfg.MusicEnabled, "value %q", raw)
	}
}

func TestDatabaseMaxConnsDefaultAndOverride(t *testing.T) {
	t.Setenv("DISCORD_TOKEN", "test-token")
	t.Setenv("DATABASE_URL", "postgres://specter:specter@localhost:5432/specter?sslmode=disable")

	cfg, err := loadWithMusic(t, "true")
	require.NoError(t, err)
	assert.Equal(t, 10, cfg.DatabaseMaxConns)

	t.Setenv("DATABASE_MAX_CONNS", "5")
	cfg, err = loadWithMusic(t, "true")
	require.NoError(t, err)
	assert.Equal(t, 5, cfg.DatabaseMaxConns)

	t.Setenv("DATABASE_MAX_CONNS", "0")
	_, err = loadWithMusic(t, "true")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "DATABASE_MAX_CONNS")
}

func TestMusicEnabledInvalidFailsFast(t *testing.T) {
	_, err := loadWithMusic(t, "flase")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "MUSIC_ENABLED")
}
