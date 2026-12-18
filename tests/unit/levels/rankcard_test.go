package levels_test

import (
	"bytes"
	"context"
	"image"
	"testing"

	_ "image/png"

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
