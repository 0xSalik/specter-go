package modlog

import "strings"

// maxDiffBodyRunes caps the rendered diff body so the whole fenced block
// comfortably fits Discord's 1024-character embed field limit. Context
// elision (word mode) keeps the interesting changes visible first; this
// cap is only a final safety net for total rewrites.
const maxDiffBodyRunes = 950

type diffOp struct {
	kind byte // ' ' context, '-' removed, '+' added
	text string
}

// MessageDiff renders the change between two message versions as a fenced
// ```diff block with proper +/- notation, so small edits inside long
// messages are easy to spot:
//
//	```diff
//	- the old wording
//	+ the new wording
//	```
//
// Multi-line messages are diffed line by line. Single-line messages are
// diffed word by word with long unchanged stretches elided to "…" around
// the changes (a few words of context are kept on each side).
func MessageDiff(before, after string) string {
	if before == after {
		return "```diff\n(no text changes)\n```"
	}

	var body string
	if strings.ContainsAny(before, "\n\r") || strings.ContainsAny(after, "\n\r") {
		body = renderDiffOps(diffOps(splitDiffLines(before), splitDiffLines(after)), true)
	} else {
		body = renderWordDiff(diffOps(strings.Fields(before), strings.Fields(after)))
	}
	body = capDiffBody(body)
	return "```diff\n" + body + "\n```"
}

func splitDiffLines(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	lines := strings.Split(s, "\n")
	// A trailing newline would otherwise render as a phantom empty line.
	if len(lines) > 0 && lines[len(lines)-1] == "" && strings.HasSuffix(s, "\n") {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// diffOps is a classic LCS diff over token slices.
func diffOps(a, b []string) []diffOp {
	n, m := len(a), len(b)
	// dp[i][j] = LCS length of a[i:], b[j:].
	dp := make([][]int, n+1)
	for i := range dp {
		dp[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}

	ops := make([]diffOp, 0, n+m)
	i, j := 0, 0
	for i < n && j < m {
		switch {
		case a[i] == b[j]:
			ops = append(ops, diffOp{' ', a[i]})
			i++
			j++
		case dp[i+1][j] >= dp[i][j+1]:
			ops = append(ops, diffOp{'-', a[i]})
			i++
		default:
			ops = append(ops, diffOp{'+', b[j]})
			j++
		}
	}
	for ; i < n; i++ {
		ops = append(ops, diffOp{'-', a[i]})
	}
	for ; j < m; j++ {
		ops = append(ops, diffOp{'+', b[j]})
	}
	return ops
}

// renderDiffOps renders ops one per line (line-diff mode).
func renderDiffOps(ops []diffOp, _ bool) string {
	lines := make([]string, 0, len(ops))
	for _, op := range ops {
		lines = append(lines, diffLine(op.kind, sanitizeDiffText(op.text)))
	}
	return strings.Join(lines, "\n")
}

// renderWordDiff renders word ops grouped by kind into wrapped lines, with
// long unchanged stretches collapsed to a single "…" line. A few words of
// context are kept around each change.
func renderWordDiff(ops []diffOp) string {
	const contextWords = 6
	keep := make([]bool, len(ops))
	for i, op := range ops {
		if op.kind == ' ' {
			continue
		}
		for k := i - contextWords; k <= i+contextWords; k++ {
			if k >= 0 && k < len(ops) {
				keep[k] = true
			}
		}
	}

	var lines []string
	var cur strings.Builder
	var curKind byte
	flush := func() {
		if cur.Len() > 0 {
			lines = append(lines, diffLine(curKind, cur.String()))
			cur.Reset()
		}
	}
	elided := false
	for i, op := range ops {
		if !keep[i] {
			if !elided {
				flush()
				lines = append(lines, diffLine(' ', "…"))
				elided = true
			}
			continue
		}
		elided = false
		text := sanitizeDiffText(op.text)
		if cur.Len() > 0 && (op.kind != curKind || cur.Len()+1+len([]rune(text)) > 56) {
			flush()
		}
		if cur.Len() == 0 {
			curKind = op.kind
		} else {
			cur.WriteByte(' ')
		}
		cur.WriteString(text)
	}
	flush()
	return strings.Join(lines, "\n")
}

func diffLine(kind byte, text string) string {
	prefix := string([]byte{kind, ' '})
	if kind == ' ' {
		prefix = "  "
	}
	if text == "" {
		return strings.TrimRight(prefix, " ")
	}
	return prefix + text
}

// sanitizeDiffText neutralizes fence-breaking triple backticks inside the
// original message content.
func sanitizeDiffText(s string) string {
	return strings.ReplaceAll(s, "```", "``\u200b`")
}

func capDiffBody(body string) string {
	r := []rune(body)
	if len(r) <= maxDiffBodyRunes {
		return body
	}
	cut := string(r[:maxDiffBodyRunes])
	if idx := strings.LastIndex(cut, "\n"); idx > 0 {
		cut = cut[:idx]
	}
	return cut + "\n… diff truncated"
}
