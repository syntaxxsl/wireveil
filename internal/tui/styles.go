package tui

import (
	"fmt"
	"strings"

	lipgloss "github.com/charmbracelet/lipgloss"
)

var (
	colorBorder  = lipgloss.Color("237")
	colorMuted   = lipgloss.Color("244")
	colorText    = lipgloss.Color("252")
	colorGreen   = lipgloss.Color("78")
	colorCyan    = lipgloss.Color("81")
	colorYellow  = lipgloss.Color("221")
	colorRed     = lipgloss.Color("203")
	colorBlue    = lipgloss.Color("75")
	colorMagenta = lipgloss.Color("176")

	styleBorder      = lipgloss.NewStyle().Border(lipgloss.NormalBorder()).BorderForeground(colorBorder)
	styleHeader      = lipgloss.NewStyle().Foreground(colorText).Bold(true).Padding(0, 1)
	styleSelected    = lipgloss.NewStyle().Background(lipgloss.Color("236")).Foreground(colorText)
	styleMuted       = lipgloss.NewStyle().Foreground(colorMuted)
	styleTabActive   = lipgloss.NewStyle().Foreground(colorText).Bold(true).Underline(true)
	styleTabInactive = lipgloss.NewStyle().Foreground(colorMuted)
)

func methodStyle(method string) lipgloss.Style {
	switch method {
	case "GET":
		return lipgloss.NewStyle().Foreground(colorGreen)
	case "POST":
		return lipgloss.NewStyle().Foreground(colorBlue)
	case "PUT", "PATCH":
		return lipgloss.NewStyle().Foreground(colorYellow)
	case "DELETE":
		return lipgloss.NewStyle().Foreground(colorRed)
	default:
		return lipgloss.NewStyle().Foreground(colorMuted)
	}
}

func statusStyle(code int) lipgloss.Style {
	switch {
	case code >= 200 && code < 300:
		return lipgloss.NewStyle().Foreground(colorGreen)
	case code >= 300 && code < 400:
		return lipgloss.NewStyle().Foreground(colorCyan)
	case code >= 400 && code < 500:
		return lipgloss.NewStyle().Foreground(colorYellow)
	case code >= 500:
		return lipgloss.NewStyle().Foreground(colorRed)
	default:
		return lipgloss.NewStyle().Foreground(colorMuted)
	}
}

func shortID(id string) string {
	if len(id) <= 4 {
		return id
	}
	return id[len(id)-4:]
}

func truncate(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if len(s) <= n {
		return s
	}
	if n <= 3 {
		return s[:n]
	}
	return s[:n-3] + "..."
}

func formatHeaders(h map[string][]string) string {
	if len(h) == 0 {
		return "(none)"
	}
	keys := make([]string, 0, len(h))
	for k := range h {
		keys = append(keys, k)
	}
	// stable-ish: sort
	sortStrings(keys)
	var b strings.Builder
	for _, k := range keys {
		for _, v := range h[k] {
			fmt.Fprintf(&b, "%s: %s\n", k, v)
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

func sortStrings(s []string) {
	// simple insertion sort to avoid import cycle concerns
	for i := 1; i < len(s); i++ {
		j := i
		for j > 0 && s[j-1] > s[j] {
			s[j-1], s[j] = s[j], s[j-1]
			j--
		}
	}
}
