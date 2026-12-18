package fun

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestYtCookiesArg(t *testing.T) {
	args, err := ytCookiesArg("")
	if err != nil || args != nil {
		t.Fatalf("empty path: args=%v err=%v, want nil,nil", args, err)
	}

	if _, err := ytCookiesArg(filepath.Join(t.TempDir(), "missing.txt")); err == nil {
		t.Fatal("missing cookies file should be a hard error")
	}
	if _, err := ytCookiesArg(t.TempDir()); err == nil {
		t.Fatal("directory as cookies file should be a hard error")
	}

	f := filepath.Join(t.TempDir(), "cookies.txt")
	if err := os.WriteFile(f, []byte("# Netscape HTTP Cookie File\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	args, err = ytCookiesArg(f)
	if err != nil || len(args) != 2 || args[0] != "--cookies" || args[1] != f {
		t.Fatalf("valid file: args=%v err=%v", args, err)
	}
}

func TestDownloadFailureHint(t *testing.T) {
	botCheck := "ERROR: [youtube] x: Sign in to confirm you’re not a bot. Use --cookies"
	if got := downloadFailureHint(botCheck); !strings.Contains(got, "YTDLP_COOKIES_FILE") {
		t.Fatalf("bot-check hint missing cookies guidance: %q", got)
	}
	if got := downloadFailureHint("ERROR: [youtube] x: Video unavailable"); got != "ERROR: [youtube] x: Video unavailable" {
		t.Fatalf("generic hint = %q", got)
	}
	if got := downloadFailureHint("File is larger than max-filesize (25 MiB)"); !strings.Contains(got, "24 MB") {
		t.Fatalf("size hint = %q", got)
	}
}
