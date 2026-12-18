package fun

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/0xSalik/specter/internal/core"
)

// discordFileLimit is the default non-boosted upload limit (25 MB).
const discordFileLimit = 25 * 1024 * 1024

func handleTikTok(c *core.Context) { download(c, nil) }

func handleYTDownload(c *core.Context) {
	download(c, []string{"--format", "bestvideo[height<=720]+bestaudio/best[height<=720]"})
}

func download(c *core.Context, extraArgs []string) {
	rawURL := c.StringOpt("url", "")
	if !strings.HasPrefix(rawURL, "http") {
		_ = c.Errorf("You must provide a valid URL.", nil)
		return
	}
	_ = c.Defer(false)

	bin := c.Config.YTDLPPath
	if bin == "" {
		bin = "yt-dlp"
	}
	if _, err := exec.LookPath(bin); err != nil {
		_ = c.Errorf("Downloads are unavailable: yt-dlp is not installed on the host.", nil)
		return
	}

	tmpDir, err := os.MkdirTemp("", "specter-dl-*")
	if err != nil {
		_ = c.Errorf("Failed to prepare a temporary download directory.", err)
		return
	}
	defer os.RemoveAll(tmpDir)

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	// Cap the download at source: post-download size checks alone would
	// let yt-dlp pull gigabytes onto a low-memory host first.
	args := []string{"--no-playlist", "--no-warnings", "--max-filesize", "24M", "-o", filepath.Join(tmpDir, "media.%(ext)s")}

	cookiesPath := ""
	if c.Config != nil {
		cookiesPath = c.Config.YTDLPCOOKIESFile
	}
	cookieArgs, err := ytCookiesArg(cookiesPath)
	if err != nil {
		_ = c.Errorf(err.Error(), nil)
		return
	}
	args = append(args, cookieArgs...)
	args = append(args, extraArgs...)
	args = append(args, rawURL)

	cmd := exec.CommandContext(ctx, bin, args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		_ = c.Errorf("Failed to download that media: "+downloadFailureHint(string(out)), err)
		return
	}

	path, err := firstFile(tmpDir)
	if err != nil {
		_ = c.Errorf("The download produced no file.", err)
		return
	}
	info, err := os.Stat(path)
	if err != nil {
		_ = c.Errorf("Could not read the downloaded file.", err)
		return
	}
	if info.Size() > discordFileLimit {
		_ = c.Errorf(fmt.Sprintf("The downloaded file is %.1f MB, which exceeds Discord's 25 MB upload limit.", float64(info.Size())/1024/1024), nil)
		return
	}

	data, err := os.ReadFile(path)
	if err != nil {
		_ = c.Errorf("Could not read the downloaded file.", err)
		return
	}
	e := c.Embed().Title("Download Complete").Description("Here is your media.").AsSuccess().Build()
	_ = c.ReplyFile(e, filepath.Base(path), data)
}

// ytCookiesArg translates the configured cookies file into yt-dlp args.
// Empty config means no cookies. A configured path that is missing (or a
// directory) is a hard error with guidance, never a silent skip: on most
// cloud IPs YouTube downloads fail without cookies, and the operator (who
// set the path) deserves to know why.
func ytCookiesArg(path string) ([]string, error) {
	if path == "" {
		return nil, nil
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return nil, fmt.Errorf("YTDLP_COOKIES_FILE is set to %q but that file does not exist inside the bot container. Export a cookies.txt from your browser (see .env.example), mount it into the container, and restart.", path)
	}
	return []string{"--cookies", path}, nil
}

// downloadFailureHint turns yt-dlp output into an actionable message. The
// YouTube bot-check wall (datacenter IPs) otherwise surfaces as a bare
// extractor error that sends operators chasing the wrong fix.
func downloadFailureHint(out string) string {
	if strings.Contains(out, "Sign in to confirm") && strings.Contains(out, "bot") {
		return "YouTube is blocking downloads from this server's IP address (bot check). TikTok downloads still work. To enable YouTube downloads, set YTDLP_COOKIES_FILE to a browser-exported cookies.txt (see .env.example) and restart the bot."
	}
	if strings.Contains(out, "max-filesize") || strings.Contains(out, "File is larger than") {
		return "The downloaded file exceeds Discord's 24 MB download cap."
	}
	return lastLine(out)
}

func firstFile(dir string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	for _, e := range entries {
		if !e.IsDir() {
			return filepath.Join(dir, e.Name()), nil
		}
	}
	return "", errors.New("no file produced")
}

func lastLine(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "unknown error"
	}
	lines := strings.Split(s, "\n")
	return lines[len(lines)-1]
}
