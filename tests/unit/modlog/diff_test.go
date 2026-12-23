package modlog_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/0xSalik/specter/internal/modlog"
)

func TestMessageDiffWordChangeInLongLine(t *testing.T) {
	var before, after []string
	for i := 0; i < 30; i++ {
		before = append(before, fmt.Sprintf("f%d", i))
		after = append(after, fmt.Sprintf("f%d", i))
	}
	before = append(before, "targetold")
	after = append(after, "targetnew")
	for i := 0; i < 30; i++ {
		before = append(before, fmt.Sprintf("g%d", i))
		after = append(after, fmt.Sprintf("g%d", i))
	}

	diff := modlog.MessageDiff(strings.Join(before, " "), strings.Join(after, " "))

	assert.True(t, strings.HasPrefix(diff, "```diff\n"), "diff must be fenced:\n%s", diff)
	assert.True(t, strings.HasSuffix(diff, "\n```"), "diff must close the fence:\n%s", diff)
	assert.Contains(t, diff, "- targetold")
	assert.Contains(t, diff, "+ targetnew")
	// Near context is kept, far context is elided.
	assert.Contains(t, diff, "f29")
	assert.Contains(t, diff, "g0")
	assert.NotContains(t, diff, "f0")
	assert.NotContains(t, diff, "g29")
	assert.Contains(t, diff, "…")
}

func TestMessageDiffLineMode(t *testing.T) {
	diff := modlog.MessageDiff("line1\nremove me\nline3", "line1\nadded\nline3")
	assert.Contains(t, diff, "  line1")
	assert.Contains(t, diff, "- remove me")
	assert.Contains(t, diff, "+ added")
	assert.Contains(t, diff, "  line3")
}

func TestMessageDiffEmptyBefore(t *testing.T) {
	diff := modlog.MessageDiff("", "brand new message")
	assert.Contains(t, diff, "+ brand new message")
}

func TestMessageDiffIdentical(t *testing.T) {
	assert.Contains(t, modlog.MessageDiff("same", "same"), "(no text changes)")
}

func TestMessageDiffFitsEmbedField(t *testing.T) {
	var before, after []string
	for i := 0; i < 400; i++ {
		before = append(before, fmt.Sprintf("old%d", i))
		after = append(after, fmt.Sprintf("new%d", i))
	}
	diff := modlog.MessageDiff(strings.Join(before, " "), strings.Join(after, " "))
	require.LessOrEqual(t, len([]rune(diff)), 1024, "fenced diff must fit an embed field: %d runes", len([]rune(diff)))
	assert.Contains(t, diff, "truncated")
}

func TestMessageDiffNeutralizesFences(t *testing.T) {
	diff := modlog.MessageDiff("a ``` b", "a ```` b")
	// Only the outer fence may be a run of three backticks at line starts.
	for _, line := range strings.Split(diff, "\n")[1 : len(strings.Split(diff, "\n"))-1] {
		assert.NotContains(t, line, "```")
	}
}
