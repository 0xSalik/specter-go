package events

import (
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
)

// A drag across several channels: the dragged channel moves by >1 while
// every bystander shifts by exactly one. Only the dragged channel is
// primary; bystanders must not each become a log message.
func TestSummarizeMovesLongDrag(t *testing.T) {
	moves := []channelMove{
		{ChannelID: "dragged", BeforePos: 2, AfterPos: 7, Seq: 1},
		{ChannelID: "b1", BeforePos: 3, AfterPos: 2, Seq: 2},
		{ChannelID: "b2", BeforePos: 4, AfterPos: 3, Seq: 3},
		{ChannelID: "b3", BeforePos: 5, AfterPos: 4, Seq: 4},
		{ChannelID: "b4", BeforePos: 6, AfterPos: 5, Seq: 5},
		{ChannelID: "b5", BeforePos: 7, AfterPos: 6, Seq: 6},
	}
	primary, shifted := summarizeMoves(moves)
	if len(primary) != 1 || primary[0].ChannelID != "dragged" {
		t.Fatalf("primary = %+v, want only dragged", primary)
	}
	if len(shifted) != 5 {
		t.Fatalf("shifted = %d entries, want 5 bystanders (suppressed from primary reporting)", len(shifted))
	}
}

// Adjacent swap: every delta is ±1, so the first channel in the burst is
// primary and the rest are reported as shifted in the same message.
func TestSummarizeMovesAdjacentSwap(t *testing.T) {
	moves := []channelMove{
		{ChannelID: "a", BeforePos: 3, AfterPos: 4, Seq: 1},
		{ChannelID: "b", BeforePos: 4, AfterPos: 3, Seq: 2},
	}
	primary, shifted := summarizeMoves(moves)
	if len(primary) != 1 || primary[0].ChannelID != "a" {
		t.Fatalf("primary = %+v, want a", primary)
	}
	if len(shifted) != 1 || shifted[0].ChannelID != "b" {
		t.Fatalf("shifted = %+v, want [b]", shifted)
	}
}

func TestSummarizeMovesEmpty(t *testing.T) {
	primary, shifted := summarizeMoves(nil)
	if primary != nil || shifted != nil {
		t.Fatalf("expected nil,nil got %v,%v", primary, shifted)
	}
}

// The collector must merge a burst into one flush, keeping the earliest
// before-state and latest after-state per channel.
func TestChannelUpdateCollectorCoalescesBurst(t *testing.T) {
	var flushes []string
	done := make(chan []*channelUpdateRecord, 1)
	c := newChannelUpdateCollector(20*time.Millisecond, func(guildID string, records []*channelUpdateRecord) {
		flushes = append(flushes, guildID)
		done <- records
	})

	ch := func(id string, pos int) *discordgo.Channel {
		return &discordgo.Channel{ID: id, GuildID: "g1", Position: pos}
	}
	// Dragged channel 2 -> 7 reported in two steps, plus a bystander.
	c.add("g1", ch("dragged", 2), ch("dragged", 5))
	c.add("g1", ch("b1", 3), ch("b1", 2))
	c.add("g1", ch("dragged", 5), ch("dragged", 7))

	select {
	case records := <-done:
		if len(records) != 2 {
			t.Fatalf("want 2 records (dragged merged + bystander), got %d", len(records))
		}
		for _, rec := range records {
			if rec.after.ID == "dragged" {
				if rec.before.Position != 2 || rec.after.Position != 7 {
					t.Fatalf("dragged before/after = %d/%d, want merged 2/7", rec.before.Position, rec.after.Position)
				}
			}
		}
	case <-time.After(2 * time.Second):
		t.Fatal("collector never flushed")
	}
	if len(flushes) != 1 {
		t.Fatalf("want exactly 1 flush, got %d", len(flushes))
	}
}

func TestDescribeChannelChanges(t *testing.T) {
	before := &discordgo.Channel{Name: "old", NSFW: false, UserLimit: 0, Topic: "a"}
	after := &discordgo.Channel{Name: "new", NSFW: true, UserLimit: 5, Topic: "b"}
	changes := describeChannelChanges(before, after)
	if len(changes) != 4 {
		t.Fatalf("want 4 changes, got %v", changes)
	}
	if got := describeChannelChanges(before, before); len(got) != 0 {
		t.Fatalf("identical snapshots produced changes: %v", got)
	}
}
