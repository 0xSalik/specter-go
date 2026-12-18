package fun

import (
	"strings"
	"testing"
)

func TestIsImageURL(t *testing.T) {
	cases := map[string]bool{
		"https://i.redd.it/abc.png":           true,
		"https://cdn.example.com/x.JPG?w=800": true,
		"https://example.com/a.gif":           true,
		"https://example.com/a.webp":          true,
		"https://example.com/a.mp4":           false,
		"https://example.com/video":           false,
		"":                                    false,
	}
	for raw, want := range cases {
		if got := isImageURL(raw); got != want {
			t.Errorf("isImageURL(%q) = %v, want %v", raw, got, want)
		}
	}
}

func TestTruncateRunes(t *testing.T) {
	if got := truncateRunes("short", 4000); got != "short" {
		t.Fatalf("short string changed: %q", got)
	}
	long := strings.Repeat("é", 5000)
	got := truncateRunes(long, 4000)
	if n := len([]rune(got)); n != 4000 {
		t.Fatalf("truncated to %d runes, want 4000", n)
	}
	if !strings.HasSuffix(got, "…") {
		t.Fatalf("truncated string does not end with ellipsis")
	}
}

func TestRandomYoMamaLocalPool(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 200; i++ {
		j := randomYoMama()
		if j == "" {
			t.Fatal("empty joke from local pool")
		}
		found := false
		for _, cand := range yoMamaPool {
			if cand == j {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("joke %q not in pool", j)
		}
		seen[j] = true
	}
	if len(seen) < 5 {
		t.Fatalf("pool seems degenerate: only %d distinct jokes in 200 draws", len(seen))
	}
}
