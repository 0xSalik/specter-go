package events

import (
	"fmt"
	"reflect"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/bwmarrin/discordgo"

	"github.com/0xSalik/specter/internal/modlog"
)

// channelUpdateDebounce is how long channel-update events are coalesced
// per guild before one summary log is emitted. Dragging a channel in the
// client fires one update for the dragged channel plus one for every
// channel it jumps over (each shifting by a single position); logging all
// of them floods the general log.
const channelUpdateDebounce = 800 * time.Millisecond

// channelUpdateRecord accumulates the earliest before-state and latest
// after-state for one channel within a debounce window.
type channelUpdateRecord struct {
	seq    int
	before *discordgo.Channel
	after  *discordgo.Channel
}

// channelMove is the pure, testable view of a channel's position change.
type channelMove struct {
	ChannelID string
	Name      string
	BeforePos int
	AfterPos  int
	Seq       int
}

// summarizeMoves splits position changes into the primary mover(s) and
// bystander channels that only shifted out of the way.
//
// A channel dragged across several others moves by more than one position
// (|delta| > 1) while every bystander shifts by exactly one in the
// opposite direction, so big movers are primary and single-steppers are
// suppressed. When everything moved by one (an adjacent swap), the first
// channel in the burst is treated as primary and the rest are reported as
// "also shifted" in the same single log message.
func summarizeMoves(moves []channelMove) (primary, shifted []channelMove) {
	if len(moves) == 0 {
		return nil, nil
	}
	sorted := append([]channelMove(nil), moves...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Seq < sorted[j].Seq })

	for _, m := range sorted {
		if abs(m.AfterPos-m.BeforePos) > 1 {
			primary = append(primary, m)
		}
	}
	if len(primary) > 0 {
		for _, m := range sorted {
			if abs(m.AfterPos-m.BeforePos) == 1 {
				shifted = append(shifted, m)
			}
		}
		return primary, shifted
	}
	return sorted[:1], sorted[1:]
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// channelUpdateCollector debounces raw ChannelUpdate events per guild and
// flushes each burst as a single callback.
type channelUpdateCollector struct {
	mu       sync.Mutex
	debounce time.Duration
	pending  map[string]map[string]*channelUpdateRecord // guildID -> channelID -> record
	timers   map[string]bool                            // guildID -> flush scheduled
	seq      int
	onFlush  func(guildID string, records []*channelUpdateRecord)
}

func newChannelUpdateCollector(debounce time.Duration, onFlush func(string, []*channelUpdateRecord)) *channelUpdateCollector {
	return &channelUpdateCollector{
		debounce: debounce,
		pending:  make(map[string]map[string]*channelUpdateRecord),
		timers:   make(map[string]bool),
		onFlush:  onFlush,
	}
}

func (c *channelUpdateCollector) add(guildID string, before, after *discordgo.Channel) {
	c.mu.Lock()
	defer c.mu.Unlock()

	guildPending, ok := c.pending[guildID]
	if !ok {
		guildPending = make(map[string]*channelUpdateRecord)
		c.pending[guildID] = guildPending
	}
	if rec, exists := guildPending[after.ID]; exists {
		rec.after = after // keep earliest before, latest after
	} else {
		c.seq++
		guildPending[after.ID] = &channelUpdateRecord{seq: c.seq, before: before, after: after}
	}
	if !c.timers[guildID] {
		c.timers[guildID] = true
		go c.flushAfter(guildID)
	}
}

func (c *channelUpdateCollector) flushAfter(guildID string) {
	time.Sleep(c.debounce)
	c.mu.Lock()
	guildPending := c.pending[guildID]
	delete(c.pending, guildID)
	delete(c.timers, guildID)
	c.mu.Unlock()

	if len(guildPending) == 0 {
		return
	}
	records := make([]*channelUpdateRecord, 0, len(guildPending))
	for _, rec := range guildPending {
		records = append(records, rec)
	}
	sort.Slice(records, func(i, j int) bool { return records[i].seq < records[j].seq })
	c.onFlush(guildID, records)
}

// describeChannelChanges returns human-readable attribute changes between
// two channel snapshots (excluding position, handled separately).
func describeChannelChanges(before, after *discordgo.Channel) []string {
	if before == nil || after == nil {
		return nil
	}
	var changes []string
	if before.Name != after.Name {
		changes = append(changes, fmt.Sprintf("name %q → %q", before.Name, after.Name))
	}
	if before.Topic != after.Topic {
		changes = append(changes, "topic changed")
	}
	if before.NSFW != after.NSFW {
		changes = append(changes, fmt.Sprintf("NSFW %s → %s", onOff(before.NSFW), onOff(after.NSFW)))
	}
	if before.UserLimit != after.UserLimit {
		changes = append(changes, fmt.Sprintf("user limit %d → %d", before.UserLimit, after.UserLimit))
	}
	if before.RateLimitPerUser != after.RateLimitPerUser {
		changes = append(changes, fmt.Sprintf("slowmode %ds → %ds", before.RateLimitPerUser, after.RateLimitPerUser))
	}
	if before.ParentID != after.ParentID {
		changes = append(changes, fmt.Sprintf("category %s → %s", categoryMention(before.ParentID), categoryMention(after.ParentID)))
	}
	if !reflect.DeepEqual(before.PermissionOverwrites, after.PermissionOverwrites) {
		changes = append(changes, "permissions changed")
	}
	return changes
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

func categoryMention(id string) string {
	if id == "" {
		return "*(none)*"
	}
	return "<#" + id + ">"
}

// flushChannelUpdates turns one debounced burst into a single modlog
// event: primary channel moves are reported as "position X → Y", attribute
// changes are listed per channel, and bystander shifts from a long drag
// are omitted entirely instead of spamming one log per shifted channel.
func (h *Handlers) flushChannelUpdates(guildID string, records []*channelUpdateRecord) {
	var moves []channelMove
	for _, rec := range records {
		if rec.before != nil && rec.before.Position != rec.after.Position {
			moves = append(moves, channelMove{
				ChannelID: rec.after.ID,
				Name:      rec.after.Name,
				BeforePos: rec.before.Position,
				AfterPos:  rec.after.Position,
				Seq:       rec.seq,
			})
		}
	}
	primary, shifted := summarizeMoves(moves)
	primaryIDs := make(map[string]bool, len(primary))
	for _, m := range primary {
		primaryIDs[m.ChannelID] = true
	}
	shiftedIDs := make(map[string]bool, len(shifted))
	for _, m := range shifted {
		shiftedIDs[m.ChannelID] = true
	}

	extra := map[string]string{}
	if len(primary) == 1 {
		extra["Channel"] = "<#" + primary[0].ChannelID + ">"
	}

	var positionLines []string
	for _, m := range primary {
		positionLines = append(positionLines, fmt.Sprintf("<#%s>: %d → %d", m.ChannelID, m.BeforePos, m.AfterPos))
	}
	if len(positionLines) > 0 {
		extra["Position"] = truncate(strings.Join(positionLines, "\n"), 1000)
	}

	// Adjacent-swap case: name the channels that traded places, compactly,
	// in the same single message. Long-drag bystanders are dropped.
	if len(primary) > 0 && len(shifted) > 0 && len(positionLines) > 0 {
		allSingleStep := true
		for _, m := range primary {
			if abs(m.AfterPos-m.BeforePos) != 1 {
				allSingleStep = false
			}
		}
		if allSingleStep {
			var shiftedLines []string
			for _, m := range shifted {
				shiftedLines = append(shiftedLines, fmt.Sprintf("<#%s>: %d → %d", m.ChannelID, m.BeforePos, m.AfterPos))
			}
			extra["Also shifted"] = truncate(strings.Join(shiftedLines, "\n"), 1000)
		}
	}

	var changeLines []string
	for _, rec := range records {
		changes := describeChannelChanges(rec.before, rec.after)
		if len(changes) == 0 {
			continue
		}
		// Pure bystanders captured only for their position shift are not
		// given their own change lines in a long drag.
		if shiftedIDs[rec.after.ID] && !primaryIDs[rec.after.ID] {
			continue
		}
		changeLines = append(changeLines, fmt.Sprintf("<#%s>: %s", rec.after.ID, strings.Join(changes, ", ")))
	}
	if len(changeLines) > 0 {
		extra["Changes"] = truncate(strings.Join(changeLines, "\n"), 1000)
	}

	if len(extra) == 0 {
		return // nothing describable changed (duplicate/no-op updates)
	}

	h.deps.Modlog.Log(h.session, modlog.ModLogEvent{
		GuildID:   guildID,
		EventType: modlog.EventChannelUpdate,
		ActorID:   "System",
		Extra:     extra,
		Timestamp: time.Now(),
	})
}
