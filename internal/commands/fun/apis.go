package fun

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/0xSalik/specter/internal/core"
	"github.com/0xSalik/specter/internal/httpx"
)

func apiCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 10*time.Second)
}

func handleAdvice(c *core.Context) {
	_ = c.Defer(false)
	ctx, cancel := apiCtx()
	defer cancel()

	var resp struct {
		Slip struct {
			Advice string `json:"advice"`
		} `json:"slip"`
	}
	if err := httpx.GetJSON(ctx, "https://api.adviceslip.com/advice", &resp); err != nil || resp.Slip.Advice == "" {
		_ = c.Errorf("Could not fetch advice right now. Please try again later.", err)
		return
	}
	_ = c.Reply(c.Embed().Title("Advice").Description(resp.Slip.Advice).Build())
}

func handleFact(c *core.Context) {
	_ = c.Defer(false)
	ctx, cancel := apiCtx()
	defer cancel()

	var resp struct {
		Text string `json:"text"`
	}
	if err := httpx.GetJSON(ctx, "https://uselessfacts.jsph.pl/api/v2/facts/random", &resp); err != nil || resp.Text == "" {
		_ = c.Errorf("Could not fetch a fact right now. Please try again later.", err)
		return
	}
	_ = c.Reply(c.Embed().Title("Random Fact").Description(resp.Text).Build())
}

func handleUrmom(c *core.Context) {
	_ = c.Defer(false)

	// The yomama-jokes.com API currently sits behind an origin that times
	// out (HTTP 522), so try it briefly and fall back to the local joke
	// pool instead of failing the command.
	joke := fetchYoMama()
	_ = c.Reply(c.Embed().Title("Yo Mama").Description(joke).Build())
}

// fetchYoMama tries the remote joke API with a short timeout, then falls
// back to a local pool so the command always produces a joke.
func fetchYoMama() string {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	var resp struct {
		Joke string `json:"joke"`
	}
	if err := httpx.GetJSON(ctx, "https://www.yomama-jokes.com/api/v1/jokes/random/", &resp); err == nil && resp.Joke != "" {
		return resp.Joke
	}
	return randomYoMama()
}

func handleCat(c *core.Context) {
	_ = c.Defer(false)
	ctx, cancel := apiCtx()
	defer cancel()

	var resp []struct {
		URL string `json:"url"`
	}
	if err := httpx.GetJSON(ctx, "https://api.thecatapi.com/v1/images/search", &resp); err != nil || len(resp) == 0 {
		_ = c.Errorf("Could not fetch a cat right now. Please try again later.", err)
		return
	}
	_ = c.Reply(c.Embed().Title("Cat").Image(resp[0].URL).Build())
}

func handleDog(c *core.Context) {
	_ = c.Defer(false)
	ctx, cancel := apiCtx()
	defer cancel()

	var resp struct {
		Message string `json:"message"`
		Status  string `json:"status"`
	}
	if err := httpx.GetJSON(ctx, "https://dog.ceo/api/breeds/image/random", &resp); err != nil || resp.Message == "" {
		_ = c.Errorf("Could not fetch a dog right now. Please try again later.", err)
		return
	}
	_ = c.Reply(c.Embed().Title("Dog").Image(resp.Message).Build())
}

func handleCapybara(c *core.Context) {
	_ = c.Defer(false)
	ctx, cancel := apiCtx()
	defer cancel()

	var resp struct {
		Data struct {
			URL string `json:"url"`
		} `json:"data"`
	}
	if err := httpx.GetJSON(ctx, "https://api.capy.lol/v1/capybara?json=true", &resp); err != nil || resp.Data.URL == "" {
		_ = c.Errorf("Could not fetch a capybara right now. Please try again later.", err)
		return
	}
	// The API hands back http:// image URLs; the same host serves HTTPS.
	imageURL := strings.Replace(resp.Data.URL, "http://", "https://", 1)
	_ = c.Reply(c.Embed().Title("Capybara").Image(imageURL).Build())
}

func handleMeme(c *core.Context) {
	_ = c.Defer(false)
	ctx, cancel := apiCtx()
	defer cancel()

	// Reddit's public .json endpoints now 403 unauthenticated/datacenter
	// clients, so use the meme-api.com mirror of r/dankmemes instead
	// (verified live: fast, no key, returns a direct image URL). Retry a
	// few times to skip NSFW/spoiler posts and non-image URLs.
	type memeResp struct {
		Title   string `json:"title"`
		URL     string `json:"url"`
		NSFW    bool   `json:"nsfw"`
		Spoiler bool   `json:"spoiler"`
	}
	for attempt := 0; attempt < 3; attempt++ {
		var post memeResp
		if err := httpx.GetJSON(ctx, "https://meme-api.com/gimme/dankmemes", &post); err != nil {
			_ = c.Errorf("Could not fetch a meme right now. Please try again later.", err)
			return
		}
		if post.NSFW || post.Spoiler || !isImageURL(post.URL) {
			continue
		}
		_ = c.Reply(c.Embed().Title(post.Title).Image(post.URL).Build())
		return
	}
	_ = c.Errorf("Could not fetch a suitable meme right now. Please try again.", nil)
}

// isImageURL reports whether the URL path ends in a common image extension
// (query strings ignored). Embeds only render static images reliably.
func isImageURL(raw string) bool {
	if raw == "" {
		return false
	}
	if u, err := url.Parse(raw); err == nil {
		raw = u.Path
	}
	ext := strings.ToLower(raw[strings.LastIndex(raw, ".")+1:])
	switch ext {
	case "jpg", "jpeg", "png", "gif", "webp":
		return true
	}
	return false
}

func handleWiki(c *core.Context) {
	query := c.StringOpt("query", "")
	_ = c.Defer(false)
	ctx, cancel := apiCtx()
	defer cancel()

	endpoint := "https://en.wikipedia.org/api/rest_v1/page/summary/" + url.PathEscape(query)
	var resp struct {
		Title       string `json:"title"`
		Extract     string `json:"extract"`
		ContentURLs struct {
			Desktop struct {
				Page string `json:"page"`
			} `json:"desktop"`
		} `json:"content_urls"`
		Thumbnail struct {
			Source string `json:"source"`
		} `json:"thumbnail"`
	}
	if err := httpx.GetJSON(ctx, endpoint, &resp); err != nil || resp.Extract == "" {
		_ = c.Errorf(fmt.Sprintf("No Wikipedia article found for %q.", query), err)
		return
	}
	// Discord embed descriptions cap at 4096 characters; long extracts
	// would be rejected outright, so truncate on a rune boundary.
	b := c.Embed().Title(resp.Title).Description(truncateRunes(resp.Extract, 4000)).Thumbnail(resp.Thumbnail.Source)
	if resp.ContentURLs.Desktop.Page != "" {
		b.Footer(resp.ContentURLs.Desktop.Page)
	}
	_ = c.Reply(b.Build())
}

// truncateRunes shortens s to at most max runes, ending with an ellipsis
// when truncation happens.
func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	if max <= 1 {
		return string(r[:max])
	}
	return string(r[:max-1]) + "…"
}
