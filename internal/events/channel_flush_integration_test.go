package events

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/0xSalik/specter/internal/core"
	"github.com/0xSalik/specter/internal/modlog"
	"github.com/0xSalik/specter/tests/integration/testdb"
)

type captureTransport struct {
	mu     sync.Mutex
	bodies []string
}

func (c *captureTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	var body string
	if req.Body != nil {
		b, _ := io.ReadAll(req.Body)
		body = string(b)
	}
	c.mu.Lock()
	c.bodies = append(c.bodies, body)
	c.mu.Unlock()
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader("{}")),
		Request:    req,
	}, nil
}

// TestFlushChannelUpdatesSendsOneLog drives the real flush path (DB channel
// routing + embed build + Discord HTTP) with a captured transport: a long
// drag must produce exactly ONE log message naming the primary move, with
// no per-bystander spam.
func TestFlushChannelUpdatesSendsOneLog(t *testing.T) {
	store, cleanup := testdb.Setup(t)
	defer cleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	_, err := store.EnsureGuild(ctx, "g1")
	require.NoError(t, err)
	general := "logchan"
	require.NoError(t, store.SetLogChannels(ctx, "g1", nil, &general, nil, nil, nil, nil, nil))

	capture := &captureTransport{}
	session, err := discordgo.New("Bot test-token")
	require.NoError(t, err)
	session.Client = &http.Client{Transport: capture}

	h := &Handlers{
		deps:    &core.Deps{Store: store, Modlog: modlog.New(store)},
		session: session,
	}

	mk := func(id, name string, before, after int, seq int) *channelUpdateRecord {
		return &channelUpdateRecord{
			seq:    seq,
			before: &discordgo.Channel{ID: id, Name: name, Position: before},
			after:  &discordgo.Channel{ID: id, Name: name, Position: after},
		}
	}

	h.flushChannelUpdates("g1", []*channelUpdateRecord{
		mk("dragged", "dragged", 2, 7, 1),
		mk("b1", "b1", 3, 2, 2),
		mk("b2", "b2", 4, 3, 3),
		mk("b3", "b3", 5, 4, 4),
	})

	capture.mu.Lock()
	defer capture.mu.Unlock()
	require.Len(t, capture.bodies, 1, "long drag must emit exactly one log message, got %d: %v", len(capture.bodies), capture.bodies)
	body := capture.bodies[0]
	assert.Contains(t, body, `"name":"Position"`)
	assert.Contains(t, body, "2 → 7")
	assert.NotContains(t, body, "<#b1>", "bystander channels must not be logged individually")
}
