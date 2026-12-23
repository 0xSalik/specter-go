// Package bot wires together every subsystem: the Discord session, the database
// store, the command router and event handlers, and the dashboard server.
package bot

import (
	"context"
	"fmt"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/rs/zerolog/log"

	"github.com/0xSalik/specter/internal/access"
	"github.com/0xSalik/specter/internal/automod"
	"github.com/0xSalik/specter/internal/config"
	"github.com/0xSalik/specter/internal/core"
	"github.com/0xSalik/specter/internal/dashboard"
	"github.com/0xSalik/specter/internal/db/queries"
	"github.com/0xSalik/specter/internal/embed"
	"github.com/0xSalik/specter/internal/events"
	"github.com/0xSalik/specter/internal/invites"
	"github.com/0xSalik/specter/internal/levels"
	"github.com/0xSalik/specter/internal/modlog"
	"github.com/0xSalik/specter/internal/music"
	"github.com/0xSalik/specter/internal/reactionroles"
	"github.com/0xSalik/specter/internal/starboard"
	"github.com/0xSalik/specter/internal/voice"

	cmdfun "github.com/0xSalik/specter/internal/commands/fun"
	cmdlevels "github.com/0xSalik/specter/internal/commands/levels"
	cmdmod "github.com/0xSalik/specter/internal/commands/moderation"
	cmdmusic "github.com/0xSalik/specter/internal/commands/music"
	cmdrr "github.com/0xSalik/specter/internal/commands/reactionroles"
	cmdserver "github.com/0xSalik/specter/internal/commands/server"
	cmdsystem "github.com/0xSalik/specter/internal/commands/system"
	cmduser "github.com/0xSalik/specter/internal/commands/user"
	cmdutils "github.com/0xSalik/specter/internal/commands/utils"
	cmdvoice "github.com/0xSalik/specter/internal/commands/voice"
)

// Bot is the top-level application.
type Bot struct {
	cfg       *config.Config
	session   *discordgo.Session
	store     *queries.Store
	deps      *core.Deps
	router    *core.Router
	dashboard *dashboard.Server
}

// New constructs the bot, its dependencies, and registers all commands/events.
func New(cfg *config.Config, store *queries.Store) (*Bot, error) {
	session, err := discordgo.New("Bot " + cfg.DiscordToken)
	if err != nil {
		return nil, fmt.Errorf("create discord session: %w", err)
	}
	session.Identify.Intents = discordgo.IntentsGuilds |
		discordgo.IntentsGuildMembers |
		discordgo.IntentsGuildMessages |
		discordgo.IntentsGuildVoiceStates |
		discordgo.IntentsGuildMessageReactions |
		discordgo.IntentsGuildInvites |
		discordgo.IntentMessageContent |
		discordgo.IntentsDirectMessages

	embed.Init(store)

	// MUSIC_ENABLED=false: keep a disabled manager (never dials Lavalink)
	// so every existing call site stays nil-safe, and skip registering the
	// music commands below. The next gateway command overwrite also removes
	// any previously-registered music commands from Discord.
	var musicMgr *music.Manager
	if cfg.MusicEnabled {
		musicMgr = music.NewManager(session, music.NodeConfig{
			Address:  cfg.LavalinkAddress,
			Password: cfg.LavalinkPassword,
			Secure:   cfg.LavalinkSecure,
		})
	} else {
		musicMgr = music.NewDisabledManager(session)
		log.Info().Msg("music module disabled (MUSIC_ENABLED=false): Lavalink will not be contacted and music commands are not registered")
	}

	deps := &core.Deps{
		Session:       session,
		Store:         store,
		Gate:          access.NewGate(store),
		Modlog:        modlog.New(store),
		MessageCache:  modlog.NewMessageCache(),
		Music:         musicMgr,
		Levels:        levels.NewEngine(store),
		Automod:       automod.NewChecker(),
		ReactionRoles: reactionroles.New(store),
		JTC:           voice.New(store),
		Invites:       invites.New(),
		Starboard:     starboard.New(store),
		Config:        cfg,
	}

	router := core.NewRouter(deps)
	registerCommands(router, cfg.MusicEnabled)

	session.AddHandler(router.Handle)
	events.Register(session, deps)

	dash, err := dashboard.New(cfg, store, session, deps.Music)
	if err != nil {
		return nil, err
	}

	return &Bot{cfg: cfg, session: session, store: store, deps: deps, router: router, dashboard: dash}, nil
}

func registerCommands(r *core.Router, musicEnabled bool) {
	cmdmod.Register(r)
	cmdlevels.Register(r)
	if musicEnabled {
		cmdmusic.Register(r)
	}
	cmdrr.Register(r)
	cmdvoice.Register(r)
	cmdfun.Register(r)
	cmduser.Register(r)
	cmdsystem.Register(r, musicEnabled)
	cmdutils.Register(r, musicEnabled)
	cmdserver.Register(r)
}

// Open connects to the gateway, registers slash commands, performs startup
// maintenance, and starts the dashboard.
func (b *Bot) Open() error {
	if err := b.session.Open(); err != nil {
		return fmt.Errorf("open gateway: %w", err)
	}
	log.Info().Str("user", b.session.State.User.String()).Msg("connected to Discord")

	appID := b.session.State.User.ID
	defs := b.router.Definitions()

	// In development, register commands to a single guild for instant updates.
	// Otherwise register globally so commands appear in every server the bot is
	// in. DEV_GUILD_ID no longer gates production: it is only a dev convenience
	// (and lets us clear stale guild-scoped commands when running in prod).
	if b.cfg.IsDevelopment() && b.cfg.DevGuildID != "" {
		if _, err := b.session.ApplicationCommandBulkOverwrite(appID, b.cfg.DevGuildID, defs); err != nil {
			return fmt.Errorf("register slash commands to dev guild: %w", err)
		}
		log.Info().Int("count", len(defs)).Msgf("registered slash commands to dev guild %s (development mode)", b.cfg.DevGuildID)
	} else {
		if _, err := b.session.ApplicationCommandBulkOverwrite(appID, "", defs); err != nil {
			return fmt.Errorf("register slash commands globally: %w", err)
		}
		log.Info().Int("count", len(defs)).Msg("registered slash commands globally (available in all servers)")

		// Clear any leftover guild-scoped commands from a previous dev run so
		// they don't appear duplicated alongside the global ones.
		if b.cfg.DevGuildID != "" {
			if _, err := b.session.ApplicationCommandBulkOverwrite(appID, b.cfg.DevGuildID, []*discordgo.ApplicationCommand{}); err != nil {
				log.Warn().Err(err).Str("guild", b.cfg.DevGuildID).Msg("could not clear stale dev-guild commands")
			} else {
				log.Info().Str("guild", b.cfg.DevGuildID).Msg("cleared stale dev-guild slash commands")
			}
		}
	}

	// Connect to the Lavalink audio node. Failures are non-fatal: the bot keeps
	// running (music commands report the backend is unavailable) and we retry
	// with backoff so the node can come up slightly after the bot. Skipped
	// entirely when the music module is disabled.
	if b.cfg.MusicEnabled {
		go b.connectLavalink(appID)
	} else {
		log.Info().Msg("skipping Lavalink connection: music module disabled")
	}

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		b.deps.JTC.CleanupStale(ctx, b.session)
	}()

	go func() {
		if err := b.dashboard.Start(); err != nil {
			log.Error().Err(err).Msg("dashboard server stopped")
		}
	}()

	return nil
}

// connectLavalink attempts to connect to the Lavalink node, retrying with a
// capped backoff so a node that starts shortly after the bot still gets picked
// up. It gives up after a number of attempts to avoid spinning forever.
func (b *Bot) connectLavalink(botUserID string) {
	if b.deps.Music == nil || !b.deps.Music.Enabled() {
		return
	}
	delay := 3 * time.Second
	for attempt := 1; attempt <= 10; attempt++ {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		err := b.deps.Music.Start(ctx, botUserID)
		cancel()
		if err == nil {
			return
		}
		log.Warn().Err(err).Int("attempt", attempt).Msgf("Lavalink not reachable, retrying in %s", delay)
		time.Sleep(delay)
		if delay < 30*time.Second {
			delay *= 2
		}
	}
	log.Error().Msg("giving up connecting to Lavalink; music commands will remain unavailable until restart")
}

// Close gracefully shuts down all subsystems.
func (b *Bot) Close() {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	b.dashboard.Shutdown(ctx)
	if b.deps.Music != nil {
		b.deps.Music.Shutdown(ctx) // no-op when the module is disabled
	}
	b.deps.Automod.Close()
	if err := b.session.Close(); err != nil {
		log.Error().Err(err).Msg("error closing discord session")
	}
}
