package events

import (
	"time"

	"github.com/bwmarrin/discordgo"

	"github.com/0xSalik/specter/internal/modlog"
)

func (h *Handlers) onChannelCreate(s *discordgo.Session, c *discordgo.ChannelCreate) {
	if c.GuildID == "" {
		return
	}
	h.deps.Modlog.Log(s, modlog.ModLogEvent{
		GuildID: c.GuildID, EventType: modlog.EventChannelUpdate, ActorID: "System",
		Extra: map[string]string{"Action": "Created", "Channel": c.Name}, Timestamp: time.Now(),
	})
}

func (h *Handlers) onChannelDelete(s *discordgo.Session, c *discordgo.ChannelDelete) {
	if c.GuildID == "" {
		return
	}
	h.deps.Modlog.Log(s, modlog.ModLogEvent{
		GuildID: c.GuildID, EventType: modlog.EventChannelUpdate, ActorID: "System",
		Extra: map[string]string{"Action": "Deleted", "Channel": c.Name}, Timestamp: time.Now(),
	})
}

func (h *Handlers) onChannelUpdate(s *discordgo.Session, c *discordgo.ChannelUpdate) {
	if c.GuildID == "" || c.Channel == nil {
		return
	}
	// Snapshot before/after: discordgo's stateful session populates
	// BeforeUpdate with the pre-edit channel. Updates are coalesced per
	// guild (see channel_update.go) so a channel drag produces one log
	// line instead of one per shifted channel.
	after := *c.Channel
	before := after
	if c.BeforeUpdate != nil {
		before = *c.BeforeUpdate
	}
	h.channelUpdates.add(c.GuildID, &before, &after)
}

func (h *Handlers) onGuildUpdate(s *discordgo.Session, g *discordgo.GuildUpdate) {
	h.deps.Modlog.Log(s, modlog.ModLogEvent{
		GuildID: g.ID, EventType: modlog.EventGuildUpdate, ActorID: "System",
		Extra: map[string]string{"Name": g.Name}, Timestamp: time.Now(),
	})
}
