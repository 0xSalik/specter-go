package system_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	cmdsystem "github.com/0xSalik/specter/internal/commands/system"
	"github.com/0xSalik/specter/internal/core"
)

// The /help category choices are baked into the command definition sent to
// Discord, so the music choice must be absent when the module is disabled.
func TestHelpChoicesReflectMusicEnabled(t *testing.T) {
	for _, tc := range []struct {
		name         string
		musicEnabled bool
		wantMusic    bool
	}{
		{"enabled", true, true},
		{"disabled", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := core.NewRouter(&core.Deps{})
			cmdsystem.Register(r, tc.musicEnabled)

			var helpChoices []string
			for _, def := range r.Definitions() {
				if def.Name != "help" {
					continue
				}
				require.NotEmpty(t, def.Options)
				for _, ch := range def.Options[0].Choices {
					helpChoices = append(helpChoices, fmt.Sprint(ch.Value))
				}
			}
			require.NotEmpty(t, helpChoices)
			if tc.wantMusic {
				assert.Contains(t, helpChoices, "music")
			} else {
				assert.NotContains(t, helpChoices, "music")
			}
			// Non-music categories are always present.
			assert.Contains(t, helpChoices, "moderation")
		})
	}
}
