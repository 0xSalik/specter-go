package fun

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"math/rand"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/fogleman/gg"

	"github.com/0xSalik/specter/internal/core"
	"github.com/0xSalik/specter/internal/httpx"
	"github.com/0xSalik/specter/internal/textfont"

	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
)

func handleTweet(c *core.Context) {
	target := c.UserOpt("user")
	text := c.StringOpt("text", "")
	if target == nil {
		_ = c.Errorf("Tag a user to generate the tweet for.", nil)
		return
	}
	if text == "" {
		_ = c.Errorf("Text is required.", nil)
		return
	}
	_ = c.Defer(false)

	ctx, cancel := apiCtx()
	defer cancel()
	avatar := fetchTweetAvatar(ctx, target.AvatarURL("128"))

	img, err := renderTweet(target, avatar, text)
	if err != nil {
		_ = c.Errorf("Failed to render the tweet image.", err)
		return
	}
	e := c.Embed().Title("Tweet").Image("attachment://tweet.png").Build()
	_ = c.ReplyFile(e, "tweet.png", img)
}

// fetchTweetAvatar downloads and decodes a user's avatar. Any failure
// returns nil, and renderTweet falls back to an initials placeholder.
func fetchTweetAvatar(ctx context.Context, url string) image.Image {
	if url == "" {
		return nil
	}
	data, err := httpx.Get(ctx, url)
	if err != nil {
		return nil
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	return img
}

type tweetCounts struct {
	Replies int64
	Reposts int64
	Likes   int64
	Views   int64
}

// randomTweetCounts makes up plausible engagement numbers. Occasionally a
// post goes "viral" so the like count jumps an order of magnitude.
func randomTweetCounts() tweetCounts {
	likes := int64(rand.Intn(20000))
	if rand.Float64() < 0.08 {
		likes *= 20
	}
	return tweetCounts{
		Replies: int64(rand.Intn(400)),
		Reposts: int64(rand.Intn(3000)),
		Likes:   likes,
		Views:   likes*int64(15+rand.Intn(30)) + int64(rand.Intn(100000)),
	}
}

// formatCount renders engagement numbers the way social apps do:
// 999, 1.2K, 3.4M.
func formatCount(n int64) string {
	switch {
	case n < 1000:
		return fmt.Sprintf("%d", n)
	case n < 1_000_000:
		return trimDecimal(fmt.Sprintf("%.1fK", float64(n)/1000))
	default:
		return trimDecimal(fmt.Sprintf("%.1fM", float64(n)/1_000_000))
	}
}

func trimDecimal(s string) string {
	return strings.Replace(s, ".0", "", 1)
}

func renderTweet(user *discordgo.User, avatar image.Image, text string) ([]byte, error) {
	const w = 800
	dc := gg.NewContext(w, 440) // height trimmed below via the final crop
	dc.SetRGB(0.09, 0.10, 0.11)
	dc.Clear()

	displayName := user.GlobalName
	if displayName == "" {
		displayName = user.Username
	}
	handle := "@" + user.Username
	timestamp := time.Now().Format("3:04 PM · Jan 2, 2006")
	counts := randomTweetCounts()

	// Header: avatar, display name (+ verified badge), handle, timestamp.
	const (
		avatarCX, avatarCY, avatarR = 56.0, 58.0, 27.0
		textX                       = 100.0
	)
	drawAvatar(dc, avatar, user, avatarCX, avatarCY, avatarR)

	if err := textfont.Load(dc, true, 26); err != nil {
		return nil, fmt.Errorf("load tweet font: %w", err)
	}
	dc.SetRGB(1, 1, 1)
	dc.DrawString(displayName, textX, 52)
	nameW, _ := dc.MeasureString(displayName)
	if user.PublicFlags&discordgo.UserFlagVerifiedBot != 0 {
		drawVerifiedBadge(dc, textX+nameW+14, 43)
	}

	if err := textfont.Load(dc, false, 19); err != nil {
		return nil, fmt.Errorf("load tweet font: %w", err)
	}
	dc.SetRGB(0.45, 0.5, 0.56)
	tw, _ := dc.MeasureString(timestamp)
	dc.DrawString(timestamp, w-40-tw, 52)

	if err := textfont.Load(dc, false, 20); err != nil {
		return nil, fmt.Errorf("load tweet font: %w", err)
	}
	dc.DrawString(handle, textX, 80)

	// Body text, wrapped to measured width.
	if err := textfont.Load(dc, false, 28); err != nil {
		return nil, fmt.Errorf("load tweet font: %w", err)
	}
	dc.SetRGB(0.95, 0.96, 0.98)
	lines := dc.WordWrap(text, w-80)
	y := 132.0
	for _, ln := range lines {
		dc.DrawString(ln, 40, y)
		y += 40
	}

	// Footer: reply / repost / like / view counts.
	footerCY := y + 22
	drawCountItem(dc, 52, footerCY, drawReplyIcon, counts.Replies)
	drawCountItem(dc, 208, footerCY, drawRepostIcon, counts.Reposts)
	drawCountItem(dc, 364, footerCY, drawHeartIcon, counts.Likes)
	drawCountItem(dc, 520, footerCY, drawViewsIcon, counts.Views)

	// Crop to the used height (context was allocated with slack).
	h := int(footerCY + 36)
	cropped := gg.NewContext(w, h)
	cropped.DrawImage(dc.Image(), 0, 0)

	var buf bytes.Buffer
	if err := cropped.EncodePNG(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func drawCountItem(dc *gg.Context, cx, cy float64, icon func(*gg.Context, float64, float64), n int64) {
	grey := func() { dc.SetRGB(0.45, 0.5, 0.56) }
	grey()
	icon(dc, cx, cy)
	if err := textfont.Load(dc, false, 19); err != nil {
		return
	}
	grey()
	dc.DrawString(formatCount(n), cx+18, cy+7)
}

// --- engagement icons (simple line drawings) ---

func drawReplyIcon(dc *gg.Context, cx, cy float64) {
	dc.SetLineWidth(2)
	dc.DrawRoundedRectangle(cx-11, cy-9, 22, 17, 6)
	dc.Stroke()
	dc.MoveTo(cx-4, cy+8)
	dc.LineTo(cx-7, cy+14)
	dc.LineTo(cx+2, cy+8)
	dc.Stroke()
}

func drawRepostIcon(dc *gg.Context, cx, cy float64) {
	dc.SetLineWidth(2.2)
	// Top arrow pointing right.
	dc.MoveTo(cx-11, cy-6)
	dc.LineTo(cx+9, cy-6)
	dc.MoveTo(cx+4, cy-11)
	dc.LineTo(cx+11, cy-6)
	dc.LineTo(cx+4, cy-1)
	// Bottom arrow pointing left.
	dc.MoveTo(cx+11, cy+6)
	dc.LineTo(cx-9, cy+6)
	dc.MoveTo(cx-4, cy+1)
	dc.LineTo(cx-11, cy+6)
	dc.LineTo(cx-4, cy+11)
	dc.Stroke()
}

func drawHeartIcon(dc *gg.Context, cx, cy float64) {
	dc.SetLineWidth(2)
	dc.MoveTo(cx, cy+11)
	dc.CubicTo(cx-13, cy+3, cx-11, cy-11, cx, cy-4)
	dc.CubicTo(cx+11, cy-11, cx+13, cy+3, cx, cy+11)
	dc.Stroke()
}

func drawViewsIcon(dc *gg.Context, cx, cy float64) {
	dc.SetLineWidth(2)
	for i, h := range []float64{8, 14, 19} {
		x := cx - 10 + float64(i)*8
		dc.DrawRectangle(x, cy+8-h, 4, h)
		dc.Stroke()
	}
}

func drawVerifiedBadge(dc *gg.Context, cx, cy float64) {
	dc.SetRGB(0.11, 0.61, 0.94) // X blue
	dc.DrawCircle(cx, cy, 9)
	dc.Fill()
	dc.SetRGB(1, 1, 1)
	dc.SetLineWidth(2.2)
	dc.MoveTo(cx-4, cy+0.5)
	dc.LineTo(cx-1, cy+3.5)
	dc.LineTo(cx+4.5, cy-3.5)
	dc.Stroke()
}

// --- avatar ---

var avatarPalette = [][3]float64{
	{0.85, 0.35, 0.35},
	{0.35, 0.65, 0.85},
	{0.45, 0.75, 0.45},
	{0.85, 0.65, 0.25},
	{0.65, 0.45, 0.85},
	{0.35, 0.75, 0.7},
}

func drawAvatar(dc *gg.Context, img image.Image, user *discordgo.User, cx, cy, r float64) {
	if img != nil {
		dc.Push()
		dc.DrawCircle(cx, cy, r)
		dc.Clip()
		size := int(r * 2)
		dc.DrawImage(coverSquare(img, size), int(cx-r), int(cy-r))
		dc.ResetClip()
		dc.Pop()
		return
	}
	// Fallback: coloured circle with the user's initials.
	seed := 0
	for _, ch := range user.Username {
		seed += int(ch)
	}
	c := avatarPalette[seed%len(avatarPalette)]
	dc.SetRGB(c[0], c[1], c[2])
	dc.DrawCircle(cx, cy, r)
	dc.Fill()

	initials := user.Username
	if user.GlobalName != "" {
		initials = user.GlobalName
	}
	parts := strings.Fields(initials)
	text := strings.ToUpper(string([]rune(parts[0])[0]))
	if len(parts) > 1 {
		text += strings.ToUpper(string([]rune(parts[1])[0]))
	}
	if err := textfont.Load(dc, true, 20); err != nil {
		return
	}
	dc.SetRGB(1, 1, 1)
	tw, _ := dc.MeasureString(text)
	dc.DrawString(text, cx-tw/2, cy+7)
}

// coverSquare center-crops and nearest-neighbour scales img to size×size.
func coverSquare(src image.Image, size int) image.Image {
	dst := image.NewRGBA(image.Rect(0, 0, size, size))
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	side := sw
	ox, oy := b.Min.X, b.Min.Y
	if sh < side {
		side = sh
	}
	ox += (sw - side) / 2
	oy += (sh - side) / 2
	for y := 0; y < size; y++ {
		sy := oy + y*side/size
		for x := 0; x < size; x++ {
			sx := ox + x*side/size
			dst.Set(x, y, src.At(sx, sy))
		}
	}
	return dst
}
