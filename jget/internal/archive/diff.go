package archive

import (
	"strconv"
	"strings"
)

// contextLines is how many unchanged lines surround a diff hunk.
const contextLines = 3

// Diff renders a unified diff between two markdown bodies. The hunk covers the
// changed middle: a changed line list, not a minimal line diff.
func Diff(oldText, newText string) string {
	oldLines := splitLines(oldText)
	newLines := splitLines(newText)
	if strings.Join(oldLines, "\n") == strings.Join(newLines, "\n") {
		return ""
	}
	prefix := commonPrefix(oldLines, newLines)
	suffix := commonSuffix(oldLines[prefix:], newLines[prefix:])
	oldChanged := oldLines[prefix : len(oldLines)-suffix]
	newChanged := newLines[prefix : len(newLines)-suffix]
	before := max(0, prefix-contextLines)
	after := min(len(oldLines), len(oldLines)-suffix+contextLines)
	oldTotal := after - before
	newTotal := oldTotal - len(oldChanged) + len(newChanged)

	var b strings.Builder
	b.WriteString("--- previous\n+++ current\n")
	b.WriteString("@@ -" + strconv.Itoa(before+1) + "," + strconv.Itoa(oldTotal) +
		" +" + strconv.Itoa(before+1) + "," + strconv.Itoa(newTotal) + " @@\n")
	writeLines(&b, " ", oldLines[before:prefix])
	writeLines(&b, "-", oldChanged)
	writeLines(&b, "+", newChanged)
	writeLines(&b, " ", oldLines[len(oldLines)-suffix:after])
	return b.String()
}

// writeLines emits lines with a prefix.
func writeLines(b *strings.Builder, prefix string, lines []string) {
	for _, line := range lines {
		b.WriteString(prefix)
		b.WriteString(line)
		b.WriteString("\n")
	}
}

// commonPrefix counts equal leading lines.
func commonPrefix(a, b []string) int {
	n := min(len(a), len(b))
	i := 0
	for i < n && a[i] == b[i] {
		i++
	}
	return i
}

// commonSuffix counts equal trailing lines.
func commonSuffix(a, b []string) int {
	n := min(len(a), len(b))
	i := 0
	for i < n && a[len(a)-1-i] == b[len(b)-1-i] {
		i++
	}
	return i
}

// splitLines splits text into lines without their terminators.
func splitLines(text string) []string {
	text = strings.TrimSuffix(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}
