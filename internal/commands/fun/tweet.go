package fun

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/fogleman/gg"

	"github.com/0xSalik/specter/internal/core"
	"github.com/0xSalik/specter/internal/textfont"
)

func handleTweet(c *core.Context) {
	username := c.StringOpt("username", "")
	text := c.StringOpt("text", "")
	if username == "" || text == "" {
		_ = c.Errorf("A username and text are required.", nil)
		return
	}
	_ = c.Defer(false)

	img, err := renderTweet(username, text)
	if err != nil {
		_ = c.Errorf("Failed to render the tweet image.", err)
		return
	}
	e := c.Embed().Title("Tweet").Image("attachment://tweet.png").Build()
	_ = c.ReplyFile(e, "tweet.png", img)
}

func renderTweet(name, text string) ([]byte, error) {
	const w = 800
	lines := wrapText(text, 60)
	h := 200 + len(lines)*40

	dc := gg.NewContext(w, h)
	dc.SetRGB(0.08, 0.09, 0.10) // X dark mode
	dc.Clear()

	// Avatar circle.
	dc.SetRGB(0.35, 0.38, 0.45)
	dc.DrawCircle(60, 70, 32)
	dc.Fill()

	// Fonts come from the embedded Go family (see internal/textfont), so
	// text always renders. A load failure is a hard error: rendering a
	// textless card silently is the bug this replaces.
	if err := textfont.Load(dc, true, 28); err != nil {
		return nil, fmt.Errorf("load tweet font: %w", err)
	}
	dc.SetRGB(1, 1, 1)
	dc.DrawString(name, 110, 62)

	if err := textfont.Load(dc, false, 22); err != nil {
		return nil, fmt.Errorf("load tweet font: %w", err)
	}
	dc.SetRGB(0.45, 0.5, 0.56)
	dc.DrawString("@"+strings.ToLower(strings.ReplaceAll(name, " ", "")), 110, 92)

	if err := textfont.Load(dc, false, 30); err != nil {
		return nil, fmt.Errorf("load tweet font: %w", err)
	}
	dc.SetRGB(0.95, 0.96, 0.98)
	y := 150.0
	for _, ln := range lines {
		dc.DrawString(ln, 40, y)
		y += 40
	}

	var buf bytes.Buffer
	if err := dc.EncodePNG(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func wrapText(s string, max int) []string {
	words := strings.Fields(s)
	var lines []string
	var cur string
	for _, w := range words {
		if len(cur)+len(w)+1 > max {
			lines = append(lines, cur)
			cur = w
		} else if cur == "" {
			cur = w
		} else {
			cur += " " + w
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	if len(lines) == 0 {
		lines = []string{""}
	}
	return lines
}
