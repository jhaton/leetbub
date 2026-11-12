package ui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Tokyo Night palette (LazyVim's default colorscheme).
var (
	cBg        = lipgloss.Color("#1a1b26")
	cBgDark    = lipgloss.Color("#16161e")
	cBgHi      = lipgloss.Color("#292e42")
	cSel       = lipgloss.Color("#283457")
	cFg        = lipgloss.Color("#c0caf5")
	cFgDark    = lipgloss.Color("#a9b1d6")
	cComment   = lipgloss.Color("#565f89")
	cGutter    = lipgloss.Color("#3b4261")
	cBlue      = lipgloss.Color("#7aa2f7")
	cCyan      = lipgloss.Color("#7dcfff")
	cMagenta   = lipgloss.Color("#bb9af7")
	cOrange    = lipgloss.Color("#ff9e64")
	cYellow    = lipgloss.Color("#e0af68")
	cGreen     = lipgloss.Color("#9ece6a")
	cTeal      = lipgloss.Color("#1abc9c")
	cRed       = lipgloss.Color("#f7768e")
	cBorderOff = lipgloss.Color("#3b4261")
)

var (
	sFg      = lipgloss.NewStyle().Foreground(cFg)
	sDim     = lipgloss.NewStyle().Foreground(cComment)
	sBold    = lipgloss.NewStyle().Foreground(cFg).Bold(true)
	sBlue    = lipgloss.NewStyle().Foreground(cBlue)
	sCyan    = lipgloss.NewStyle().Foreground(cCyan)
	sMagenta = lipgloss.NewStyle().Foreground(cMagenta)
	sOrange  = lipgloss.NewStyle().Foreground(cOrange)
	sYellow  = lipgloss.NewStyle().Foreground(cYellow)
	sGreen   = lipgloss.NewStyle().Foreground(cGreen)
	sRed     = lipgloss.NewStyle().Foreground(cRed)
	sTeal    = lipgloss.NewStyle().Foreground(cTeal)
	sSelOn   = lipgloss.NewStyle().Background(cSel).Bold(true)
	sSelOff  = lipgloss.NewStyle().Background(cBgHi)
)

func difficultyStyle(d string) lipgloss.Style {
	switch strings.ToLower(d) {
	case "easy":
		return sTeal
	case "medium":
		return sYellow
	case "hard":
		return sRed
	}
	return sDim
}

// fit truncates or pads a styled line to exactly w cells.
func fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	sw := ansi.StringWidth(s)
	if sw > w {
		s = ansi.Truncate(s, w, "")
		sw = ansi.StringWidth(s)
	}
	if sw < w {
		s += strings.Repeat(" ", w-sw)
	}
	return s
}

// fitBg is fit with the padding painted in a background style.
func fitBg(s string, w int, st lipgloss.Style) string {
	sw := ansi.StringWidth(s)
	if sw > w {
		return ansi.Truncate(s, w, "")
	}
	return s + st.Render(strings.Repeat(" ", w-sw))
}

// box draws a lazygit-style rounded panel with a title in the top border and
// an optional footer in the bottom border. body is clipped to the inner size.
func box(title, footer string, body []string, w, h int, focused bool) string {
	if w < 4 || h < 2 {
		return strings.Repeat(strings.Repeat(" ", max(0, w))+"\n", max(0, h-1)) + strings.Repeat(" ", max(0, w))
	}
	bc := cBorderOff
	if focused {
		bc = cGreen
	}
	bs := lipgloss.NewStyle().Foreground(bc)
	inner := w - 2

	title = ansi.Truncate(title, max(0, inner-2), "…")
	tw := ansi.StringWidth(title)
	top := bs.Render("╭─") + title + bs.Render(strings.Repeat("─", max(0, inner-1-tw))+"╮")

	footer = ansi.Truncate(footer, max(0, inner-2), "")
	fw := ansi.StringWidth(footer)
	bottom := bs.Render("╰"+strings.Repeat("─", max(0, inner-1-fw))) + footer + bs.Render("─╯")

	var b strings.Builder
	b.WriteString(top)
	side := bs.Render("│")
	for i := range h - 2 {
		b.WriteByte('\n')
		line := ""
		if i < len(body) {
			line = body[i]
		}
		b.WriteString(side)
		b.WriteString(fit(line, inner))
		b.WriteString(side)
	}
	b.WriteByte('\n')
	b.WriteString(bottom)
	return b.String()
}

// paneTitle renders "[n] Name" with lazygit-like emphasis on focus.
func paneTitle(n int, name string, focused bool) string {
	num := "[" + string(rune('0'+n)) + "]"
	if focused {
		return sGreen.Bold(true).Render(num+" "+name) + " "
	}
	return sDim.Render(num) + " " + sFg.Render(name) + " "
}

// scrollWindow returns the visible slice of lines starting at off.
func scrollWindow(lines []string, off, h int) []string {
	if off > len(lines) {
		off = len(lines)
	}
	end := min(len(lines), off+h)
	return lines[off:end]
}

func clampScroll(off, total, h int) int {
	return max(0, min(off, total-h))
}
