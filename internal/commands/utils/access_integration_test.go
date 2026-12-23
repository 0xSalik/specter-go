package utils

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/0xSalik/specter/internal/config"
	"github.com/0xSalik/specter/internal/core"
	"github.com/0xSalik/specter/tests/integration/testdb"
)

// TestAccessCommandAgainstDB drives the real /access handlers against a
// real Postgres (TEST_DATABASE_URL, skipped when unset) with Discord API
// responses stubbed locally. It proves set/list/remove round-trip through
// the same store the dashboard uses.
func TestAccessCommandAgainstDB(t *testing.T) {
	store, cleanup := testdb.Setup(t)
	defer cleanup()

	// Stub Discord interaction callbacks locally; user/role lookups fall
	// back to bare IDs on API errors (discordgo behaviour), which is all
	// the handlers need.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	oldEndpointAPI := discordgo.EndpointAPI
	discordgo.EndpointAPI = srv.URL + "/"
	t.Cleanup(func() { discordgo.EndpointAPI = oldEndpointAPI })

	session, err := discordgo.New("Bot test-token")
	require.NoError(t, err)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err = store.EnsureGuild(ctx, "g1")
	require.NoError(t, err)

	deps := &core.Deps{Session: session, Store: store, Config: &config.Config{}}
	mkCtx := func(sub string, opts []*discordgo.ApplicationCommandInteractionDataOption) *core.Context {
		return core.NewContextForTest(deps, &discordgo.InteractionCreate{
			Interaction: &discordgo.Interaction{
				ID: "1", Token: "test-token",
				Type:    discordgo.InteractionApplicationCommand,
				GuildID: "g1",
				Member:  &discordgo.Member{User: &discordgo.User{ID: "admin1"}, Permissions: discordgo.PermissionManageServer},
				Data: discordgo.ApplicationCommandInteractionData{
					Name: "access",
					Options: []*discordgo.ApplicationCommandInteractionDataOption{
						{Type: discordgo.ApplicationCommandOptionSubCommand, Name: sub, Options: opts},
					},
				},
			},
		})
	}
	groupOpt := func(g string) *discordgo.ApplicationCommandInteractionDataOption {
		return &discordgo.ApplicationCommandInteractionDataOption{Type: discordgo.ApplicationCommandOptionString, Name: "group", Value: g}
	}

	// set: allow role 111 for fun.
	handleAccess(mkCtx("set", []*discordgo.ApplicationCommandInteractionDataOption{
		groupOpt("fun"),
		{Type: discordgo.ApplicationCommandOptionRole, Name: "role", Value: "111"},
		{Type: discordgo.ApplicationCommandOptionBoolean, Name: "allowed", Value: true},
	}))
	rules, err := store.ListAccessRules(ctx, "g1", "fun")
	require.NoError(t, err)
	require.Len(t, rules, 1)
	assert.Equal(t, "role", rules[0].EntityType)
	assert.Equal(t, "111", rules[0].EntityID)
	assert.True(t, rules[0].Allowed)

	// set: deny user 222 for moderation.
	handleAccess(mkCtx("set", []*discordgo.ApplicationCommandInteractionDataOption{
		groupOpt("moderation"),
		{Type: discordgo.ApplicationCommandOptionUser, Name: "user", Value: "222"},
		{Type: discordgo.ApplicationCommandOptionBoolean, Name: "allowed", Value: false},
	}))
	rules, err = store.ListAccessRules(ctx, "g1", "moderation")
	require.NoError(t, err)
	require.Len(t, rules, 1)
	assert.Equal(t, "user", rules[0].EntityType)
	assert.False(t, rules[0].Allowed)

	// list must not panic with rules present.
	handleAccess(mkCtx("list", nil))
	handleAccess(mkCtx("list", []*discordgo.ApplicationCommandInteractionDataOption{groupOpt("fun")}))

	// set with BOTH role and user must be rejected (no new row).
	handleAccess(mkCtx("set", []*discordgo.ApplicationCommandInteractionDataOption{
		groupOpt("levels"),
		{Type: discordgo.ApplicationCommandOptionRole, Name: "role", Value: "111"},
		{Type: discordgo.ApplicationCommandOptionUser, Name: "user", Value: "222"},
		{Type: discordgo.ApplicationCommandOptionBoolean, Name: "allowed", Value: true},
	}))
	rules, err = store.ListAccessRules(ctx, "g1", "levels")
	require.NoError(t, err)
	assert.Empty(t, rules)

	// remove the role rule, then remove again (must be a clean error, no panic).
	handleAccess(mkCtx("remove", []*discordgo.ApplicationCommandInteractionDataOption{
		groupOpt("fun"),
		{Type: discordgo.ApplicationCommandOptionRole, Name: "role", Value: "111"},
	}))
	rules, err = store.ListAccessRules(ctx, "g1", "fun")
	require.NoError(t, err)
	assert.Empty(t, rules)

	handleAccess(mkCtx("remove", []*discordgo.ApplicationCommandInteractionDataOption{
		groupOpt("fun"),
		{Type: discordgo.ApplicationCommandOptionRole, Name: "role", Value: "111"},
	}))
}
