package dashboard_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/bwmarrin/discordgo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/0xSalik/specter/internal/config"
	"github.com/0xSalik/specter/internal/dashboard"
	"github.com/0xSalik/specter/internal/db/queries"
	"github.com/0xSalik/specter/internal/music"
)

func newServerWithManager(t *testing.T, mus *music.Manager) *dashboard.Server {
	t.Helper()
	session, err := discordgo.New("Bot test-token")
	require.NoError(t, err)
	cfg := &config.Config{DashboardPort: 0, DiscordClientID: "id", DiscordRedirectURI: "http://localhost/auth/callback"}
	srv, err := dashboard.New(cfg, queries.New(nil), session, mus)
	require.NoError(t, err)
	return srv
}

// When MUSIC_ENABLED=false the music-player routes must not exist at all
// (404), while the rest of the dashboard keeps working.
func TestMusicRoutesNotMountedWhenDisabled(t *testing.T) {
	session, err := discordgo.New("Bot test-token")
	require.NoError(t, err)
	srv := newServerWithManager(t, music.NewDisabledManager(session))
	assert.False(t, srv.MusicEnabled())

	handler := srv.Routes()
	ts := httptest.NewServer(handler)
	defer ts.Close()

	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

	for _, path := range []string{
		"/music-player/123",
		"/music-player/123/state",
	} {
		resp, err := client.Get(ts.URL + path)
		require.NoError(t, err)
		resp.Body.Close()
		assert.Equal(t, http.StatusNotFound, resp.StatusCode, path)
	}

	resp, err := client.Post(ts.URL+"/music-player/123/control", "", nil)
	require.NoError(t, err)
	resp.Body.Close()
	assert.Equal(t, http.StatusNotFound, resp.StatusCode)

	// Health (used by the Docker HEALTHCHECK / deploy script) still works.
	resp, err = client.Get(ts.URL + "/health")
	require.NoError(t, err)
	resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)
}

// With an enabled manager the route exists: an unauthenticated request is
// redirected to /login by requireSession rather than 404ing.
func TestMusicRoutesMountedWhenEnabled(t *testing.T) {
	session, err := discordgo.New("Bot test-token")
	require.NoError(t, err)
	srv := newServerWithManager(t, music.NewManager(session, music.NodeConfig{}))
	assert.True(t, srv.MusicEnabled())

	ts := httptest.NewServer(srv.Routes())
	defer ts.Close()

	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Get(ts.URL + "/music-player/123")
	require.NoError(t, err)
	defer resp.Body.Close()
	assert.Equal(t, http.StatusTemporaryRedirect, resp.StatusCode)
	assert.Equal(t, "/login", resp.Header.Get("Location"))
}
