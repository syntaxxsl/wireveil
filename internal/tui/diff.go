package tui

import (
	"fmt"
	"strings"

	lipgloss "github.com/charmbracelet/lipgloss"
)

var (
	diffAddStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("78"))
	diffDelStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("203"))
	diffHunkStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("244"))
)

// UnifiedDiff produces a simple line-by-line unified diff with +/- lines.
func UnifiedDiff(base, current string) string {
	baseLines := strings.Split(base, "\n")
	curLines := strings.Split(current, "\n")

	// LCS-based diff.
	lcs := make([][]int, len(baseLines)+1)
	for i := range lcs {
		lcs[i] = make([]int, len(curLines)+1)
	}
	for i := len(baseLines) - 1; i >= 0; i-- {
		for j := len(curLines) - 1; j >= 0; j-- {
			if baseLines[i] == curLines[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else if lcs[i+1][j] >= lcs[i][j+1] {
				lcs[i][j] = lcs[i+1][j]
			} else {
				lcs[i][j] = lcs[i][j+1]
			}
		}
	}

	var b strings.Builder
	i, j := 0, 0
	contextLines := 3
	// We'll emit all lines with +/- and = for context.
	type entry struct {
		kind byte // ' ', '+', '-'
		text string
	}
	var entries []entry
	for i < len(baseLines) || j < len(curLines) {
		if i < len(baseLines) && j < len(curLines) && baseLines[i] == curLines[j] {
			entries = append(entries, entry{' ', baseLines[i]})
			i++
			j++
		} else if j < len(curLines) && (i == len(baseLines) || lcs[i][j+1] >= lcs[i+1][j]) {
			entries = append(entries, entry{'+', curLines[j]})
			j++
		} else if i < len(baseLines) {
			entries = append(entries, entry{'-', baseLines[i]})
			i++
		} else {
			break
		}
	}

	// Render with context: show all for simplicity but color +/-.
	for _, e := range entries {
		switch e.kind {
		case '+':
			fmt.Fprintln(&b, diffAddStyle.Render("+"+e.text))
		case '-':
			fmt.Fprintln(&b, diffDelStyle.Render("-"+e.text))
		default:
			fmt.Fprintln(&b, " "+e.text)
		}
	}
	_ = contextLines
	return strings.TrimRight(b.String(), "\n")
}
