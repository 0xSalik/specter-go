package levels_test

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/0xSalik/specter/internal/levels"
)

// TestRenderRankCardDrawsText guards the same class of bug as the blank
// tweet image: text must be drawn from the embedded font on every host,
// including containers with no system fonts at the expected paths.
func TestRenderRankCardDrawsText(t *testing.T) {
	t.Setenv("SPECTER_FONT", "")
	png, err := levels.RenderRankCard(context.Background(), levels.RankCardData{
		Username: "Tester", Level: 3, Rank: 2, XP: 250, TotalMsgs: 42,
	})
	require.NoError(t, err)

	img, _, err := image.Decode(bytes.NewReader(png))
	require.NoError(t, err)

	b := img.Bounds()
	bright := 0
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, _ := img.At(x, y).RGBA()
			if r>>8 > 180 && g>>8 > 180 && bl>>8 > 180 {
				bright++
			}
		}
	}
	assert.Greater(t, bright, 200, "rank card has almost no bright pixels; text was not drawn")
}

// TestRenderRankCardFetchesAvatar covers the Discord-CDN avatar fetch: a
// served avatar must appear in the avatar circle, and a failed fetch must
// fall back to the placeholder instead of erroring the whole card.
func TestRenderRankCardFetchesAvatar(t *testing.T) {
	t.Setenv("SPECTER_FONT", "")

	avatar := image.NewRGBA(image.Rect(0, 0, 20, 20))
	for y := 0; y < 20; y++ {
		for x := 0; x < 20; x++ {
			avatar.Set(x, y, color.RGBA{255, 0, 0, 255})
		}
	}
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, avatar))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(buf.Bytes())
	}))
	defer srv.Close()

	data := levels.RankCardData{Username: "Tester", Level: 1, Rank: 1, XP: 10, TotalMsgs: 1}

	pngBytes, err := levels.RenderRankCard(context.Background(), levels.RankCardData{
		Username: data.Username, Level: data.Level, Rank: data.Rank, XP: data.XP, TotalMsgs: data.TotalMsgs, AvatarURL: srv.URL + "/avatar.png",
	})
	require.NoError(t, err)
	img, _, err := image.Decode(bytes.NewReader(pngBytes))
	require.NoError(t, err)
	r, g, b, _ := img.At(90, 140).RGBA() // avatar circle centre
	assert.Greater(t, int(r>>8), 200, "avatar centre should be the fetched red avatar")
	assert.Less(t, int(g>>8), 80)
	assert.Less(t, int(b>>8), 80)

	// Unreachable avatar URL: placeholder circle, still a valid card.
	pngBytes, err = levels.RenderRankCard(context.Background(), levels.RankCardData{
		Username: "Tester", Level: 1, Rank: 1, XP: 10, TotalMsgs: 1, AvatarURL: "http://127.0.0.1:1/avatar.png",
	})
	require.NoError(t, err)
	assert.NotEmpty(t, pngBytes)
}
