package music_test

import (
	"context"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/0xSalik/specter/internal/music"
)

// TestDisabledManagerNeverTouchesLavalink is the core guarantee behind
// MUSIC_ENABLED=false (1 GB hosts): no disgolink client is created, Start
// refuses, and every operation reports ErrDisabled instead of ErrNotReady.
func TestDisabledManagerNeverTouchesLavalink(t *testing.T) {
	session, err := discordgo.New("Bot test-token")
	require.NoError(t, err)

	m := music.NewDisabledManager(session)
	assert.False(t, m.Enabled())
	assert.False(t, m.Ready())

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	assert.ErrorIs(t, m.Start(ctx, "100000000000000000"), music.ErrDisabled)

	_, loadErr := m.Load(ctx, "test query")
	assert.ErrorIs(t, loadErr, music.ErrDisabled)

	_, _, playErr := m.Play(ctx, "123", "456", "789", nil)
	assert.ErrorIs(t, playErr, music.ErrDisabled)

	_, _, addErr := m.Add(ctx, "123", "456", "789", nil, false)
	assert.ErrorIs(t, addErr, music.ErrDisabled)

	assert.ErrorIs(t, m.Leave("123"), music.ErrDisabled)

	_, ok := m.Get("123")
	assert.False(t, ok)

	assert.NotPanics(t, func() { m.Shutdown(ctx) })
}

func TestEnabledManagerReportsEnabled(t *testing.T) {
	session, err := discordgo.New("Bot test-token")
	require.NoError(t, err)

	m := music.NewManager(session, music.NodeConfig{})
	assert.True(t, m.Enabled())
	// Constructed but not started: not ready, but NOT disabled.
	assert.False(t, m.Ready())
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_, loadErr := m.Load(ctx, "test query")
	assert.ErrorIs(t, loadErr, music.ErrNotReady)
}

func TestNilManagerIsDisabled(t *testing.T) {
	var m *music.Manager
	assert.False(t, m.Enabled())
	assert.False(t, m.Ready())
	assert.NotPanics(t, func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		m.Shutdown(ctx)
	})
}
