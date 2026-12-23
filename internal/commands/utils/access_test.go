package utils

import (
	"fmt"
	"testing"

	"github.com/bwmarrin/discordgo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/0xSalik/specter/internal/core"
)

// The /access command must mirror the dashboard: list/set/remove over the
// same groups, with the music group present only when the module is on.
func TestAccessCommandRegistration(t *testing.T) {
	for _, tc := range []struct {
		name         string
		musicEnabled bool
		wantMusic    bool
	}{
		{"music on", true, true},
		{"music off", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := core.NewRouter(&core.Deps{})
			Register(r, tc.musicEnabled)

			var access *discordgo.ApplicationCommand
			for _, def := range r.Definitions() {
				if def.Name == "access" {
					access = def
				}
			}
			require.NotNil(t, access, "/access must be registered")

			subs := map[string]*discordgo.ApplicationCommandOption{}
			for _, o := range access.Options {
				subs[o.Name] = o
				assert.Equal(t, discordgo.ApplicationCommandOptionSubCommand, o.Type, "option %s", o.Name)
				// Discord rejects registrations where a required option
				// follows an optional one (50035) — caught live against
				// the real API, now guarded here.
				seenOptional := false
				for _, sub := range o.Options {
					if sub.Required {
						assert.False(t, seenOptional, "subcommand %s: required option %q after optional", o.Name, sub.Name)
					} else {
						seenOptional = true
					}
				}
			}
			for _, want := range []string{"list", "set", "remove"} {
				assert.Contains(t, subs, want)
			}

			// set/remove take a group choice list (with music iff enabled),
			// exactly one of role/user, and set also takes allowed.
			for _, subName := range []string{"set", "remove"} {
				opts := map[string]*discordgo.ApplicationCommandOption{}
				for _, o := range subs[subName].Options {
					opts[o.Name] = o
				}
				require.Contains(t, opts, "group")
				require.Contains(t, opts, "role")
				require.Contains(t, opts, "user")
				assert.Equal(t, discordgo.ApplicationCommandOptionRole, opts["role"].Type)
				assert.Equal(t, discordgo.ApplicationCommandOptionUser, opts["user"].Type)

				var values []string
				for _, ch := range opts["group"].Choices {
					values = append(values, fmt.Sprint(ch.Value))
				}
				if tc.wantMusic {
					assert.Contains(t, values, "music")
				} else {
					assert.NotContains(t, values, "music")
				}
				assert.Contains(t, values, "moderation")
				assert.Contains(t, values, "settings")
			}
			setOpts := map[string]*discordgo.ApplicationCommandOption{}
			for _, o := range subs["set"].Options {
				setOpts[o.Name] = o
			}
			assert.Contains(t, setOpts, "allowed")
		})
	}
}

func TestAccessGroupsMusicToggle(t *testing.T) {
	assert.NotContains(t, accessGroups(false), "music")
	assert.Contains(t, accessGroups(true), "music")
	assert.Equal(t, 8, len(accessGroups(false)))
	assert.Equal(t, 9, len(accessGroups(true)))
}
