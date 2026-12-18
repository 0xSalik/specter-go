package fun

import (
	"bytes"
	"image"
	"testing"

	_ "image/png"
)

// TestRenderTweetDrawsText is the regression test for the blank tweet image
// seen on the deployed (Alpine) server: the old renderer probed Debian font
// paths, found none, and silently skipped all text. The embedded font must
// always render, so a tweet with no bright (text-coloured) pixels fails here.
func TestRenderTweetDrawsText(t *testing.T) {
	t.Setenv("SPECTER_FONT", "")
	img, err := renderTweet("Test User", "Hello world, this is a tweet")
	if err != nil {
		t.Fatalf("renderTweet: %v", err)
	}
	decoded, _, err := image.Decode(bytes.NewReader(img))
	if err != nil {
		t.Fatalf("decode tweet png: %v", err)
	}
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
	if bright < 200 {
		t.Fatalf("tweet image has only %d bright pixels; text was not drawn (blank card)", bright)
	}
}
