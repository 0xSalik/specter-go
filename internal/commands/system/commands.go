// Package system implements general system commands: /afk, /help and /translate.
package system

import (
	"bytes"
	"context"
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"

	"github.com/0xSalik/specter/internal/core"
	"github.com/0xSalik/specter/internal/discordutil"
	"github.com/0xSalik/specter/internal/httpx"
)

const group = "system"

// Register wires the system commands into the router. musicEnabled controls
// whether the music category is offered in /help.
func Register(r *core.Router, musicEnabled bool) {
	r.Register(core.Command{Group: group, Handler: handleAFK, Def: &discordgo.ApplicationCommand{
		Name: "afk", Description: "Set your AFK status",
		Options: []*discordgo.ApplicationCommandOption{{Type: discordgo.ApplicationCommandOptionString, Name: "reason", Description: "Reason", Required: false}},
	}})
	r.Register(core.Command{Group: group, Handler: handleHelp, Def: &discordgo.ApplicationCommand{
		Name: "help", Description: "Show command help",
		Options: []*discordgo.ApplicationCommandOption{{Type: discordgo.ApplicationCommandOptionString, Name: "category", Description: "Category", Required: false,
			Choices: helpCategoryChoices(musicEnabled)}},
	}})
	r.Register(core.Command{Group: group, Handler: handleTranslate, Def: &discordgo.ApplicationCommand{
		Name: "translate", Description: "Translate text to another language",
		Options: []*discordgo.ApplicationCommandOption{
			{Type: discordgo.ApplicationCommandOptionString, Name: "text", Description: "Text to translate", Required: true},
			{Type: discordgo.ApplicationCommandOptionString, Name: "target_language", Description: "Target language code, e.g. es, fr, de", Required: true},
			{Type: discordgo.ApplicationCommandOptionString, Name: "source_language", Description: "Source language code (default: en)", Required: false},
		},
	}})
}

func handleAFK(c *core.Context) {
	reason := c.StringOpt("reason", "AFK")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.Store.SetAFK(ctx, c.GuildID, c.UserID, reason); err != nil {
		_ = c.Errorf("Failed to set your AFK status.", err)
		return
	}
	_ = c.ReplyEphemeral(c.Embed().Title("AFK Set").Description("You are now AFK: " + reason).AsSuccess().Build())
}

func handleTranslate(c *core.Context) {
	text := c.StringOpt("text", "")
	target := c.StringOpt("target_language", "")
	source := c.StringOpt("source_language", "en")
	if text == "" || target == "" {
		_ = c.Errorf("Text and a target language are required.", nil)
		return
	}
	_ = c.Defer(false)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	resp, err := fetchTranslation(ctx, text, source, target)
	if err != nil {
		_ = c.Errorf("Translation failed. Please check the language codes and try again.", err)
		return
	}
	if resp.QuotaFinished || resp.ResponseStatus >= 400 {
		_ = c.Errorf("Translation quota for this server is used up right now. Please try again later.", nil)
		return
	}

	translated := resp.ResponseData.TranslatedText
	if translated == "testvalue" {
		// MyMemory carries a poisoned demo entry: the exact lowercase word
		// "hello" (en->es) translates to the literal string "testvalue".
		// Retry from en-US and pick the best real match instead.
		if strings.HasPrefix(strings.ToLower(source), "en") {
			if retry, rerr := fetchTranslation(ctx, text, "en-US", target); rerr == nil {
				if cand := bestMatchExcluding(retry, text); cand != "" {
					translated = cand
				}
			}
		}
		if translated == "testvalue" {
			_ = c.Errorf("Could not translate that text right now. Please try again.", nil)
			return
		}
	}
	if translated == "" {
		_ = c.Errorf("Translation failed. Please check the language codes and try again.", nil)
		return
	}

	_ = c.Reply(c.Embed().Title("Translation").
		Field("Source ("+source+")", truncate(text, 1000), false).
		Field("Target ("+target+")", truncate(translated, 1000), false).Build())
}

// flexInt decodes a JSON number or string-encoded number (MyMemory returns
// responseStatus inconsistently across error shapes).
type flexInt int

func (f *flexInt) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || string(b) == "null" {
		*f = 0
		return nil
	}
	if b[0] == '"' {
		s, err := strconv.Unquote(string(b))
		if err != nil {
			return err
		}
		n, err := strconv.Atoi(s)
		if err != nil {
			*f = 0
			return nil
		}
		*f = flexInt(n)
		return nil
	}
	var n int
	if err := json.Unmarshal(b, &n); err != nil {
		return err
	}
	*f = flexInt(n)
	return nil
}

type translationResp struct {
	ResponseData struct {
		TranslatedText string `json:"translatedText"`
	} `json:"responseData"`
	Matches []struct {
		Translation string  `json:"translation"`
		Match       float64 `json:"match"`
	} `json:"matches"`
	QuotaFinished  bool    `json:"quotaFinished"`
	ResponseStatus flexInt `json:"responseStatus"`
}

func fetchTranslation(ctx context.Context, text, source, target string) (translationResp, error) {
	vals := url.Values{}
	vals.Set("q", text)
	vals.Set("langpair", source+"|"+target)
	var resp translationResp
	err := httpx.GetJSON(ctx, "https://api.mymemory.translated.net/get?"+vals.Encode(), &resp)
	return resp, err
}

// bestMatchExcluding picks the highest-scored real translation from a
// MyMemory response, skipping the poisoned "testvalue" entry and strings
// identical to the source text (untranslated echoes).
func bestMatchExcluding(resp translationResp, source string) string {
	best := ""
	bestScore := -1.0
	for _, m := range resp.Matches {
		tr := strings.TrimSpace(m.Translation)
		if tr == "" || tr == "testvalue" || strings.EqualFold(tr, source) {
			continue
		}
		if m.Match > bestScore {
			best, bestScore = tr, m.Match
		}
	}
	return best
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n-1] + "…"
}

var _ = discordutil.FormatDuration
