package fun

import (
	"bytes"
	"image"
	"image/color"
	"testing"

	"github.com/bwmarrin/discordgo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	_ "image/png"
)

func testTweetUser() *discordgo.User {
	return &discordgo.User{Username: "testuser", GlobalName: "Test User"}
}

// TestRenderTweetDrawsText is the regression test for the blank tweet image
// seen on the deployed (Alpine) server: the old renderer probed Debian font
// paths, found none, and silently skipped all text. The embedded font must
// always render, so a tweet with no bright (text-coloured) pixels fails here.
func TestRenderTweetDrawsText(t *testing.T) {
	t.Setenv("SPECTER_FONT", "")
	img, err := renderTweet(testTweetUser(), nil, "Hello world, this is a tweet")
	require.NoError(t, err)

	decoded, _, err := image.Decode(bytes.NewReader(img))
	require.NoError(t, err)

	b := decoded.Bounds()
	bright := 0
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, _ := decoded.At(x, y).RGBA()
			if r>>8 > 180 && g>>8 > 180 && bl>>8 > 180 {
				bright++
			}
		}
	}
	assert.Greater(t, bright, 200, "tweet image has almost no bright pixels; text was not drawn")

	// Footer engagement counts are drawn below the body text: the bottom
	// strip must contain grey (non-background) pixels too.
	footerPixels := 0
	for y := b.Max.Y - 40; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, _, _, _ := decoded.At(x, y).RGBA()
			if r>>8 > 90 { // grey icon/count strokes on near-black bg
				footerPixels++
			}
		}
	}
	assert.Greater(t, footerPixels, 50, "footer counts/icons missing")
}

func TestRenderTweetUsesAvatarImage(t *testing.T) {
	t.Setenv("SPECTER_FONT", "")
	avatar := image.NewRGBA(image.Rect(0, 0, 30, 30))
	for y := 0; y < 30; y++ {
		for x := 0; x < 30; x++ {
			avatar.Set(x, y, color.RGBA{255, 0, 0, 255})
		}
	}
	img, err := renderTweet(testTweetUser(), avatar, "with avatar")
	require.NoError(t, err)
	decoded, _, err := image.Decode(bytes.NewReader(img))
	require.NoError(t, err)
	r, g, b, _ := decoded.At(56, 58).RGBA() // avatar circle centre
	assert.Greater(t, int(r>>8), 200, "avatar centre should be the fetched avatar (red)")
	assert.Less(t, int(g>>8), 80)
	assert.Less(t, int(b>>8), 80)
}

func TestFormatCount(t *testing.T) {
	assert.Equal(t, "0", formatCount(0))
	assert.Equal(t, "999", formatCount(999))
	assert.Equal(t, "1K", formatCount(1000))
	assert.Equal(t, "1.5K", formatCount(1530))
	assert.Equal(t, "250K", formatCount(250_000))
	assert.Equal(t, "3.4M", formatCount(3_400_000))
}
