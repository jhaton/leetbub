package ui

import (
	"regexp"
	"strings"

	"charm.land/glamour/v2"
	"charm.land/glamour/v2/styles"
	htmltomarkdown "github.com/JohannesKaufmann/html-to-markdown/v2"
)

var (
	reSup  = regexp.MustCompile(`(?s)<sup>(.*?)</sup>`)
	reSub  = regexp.MustCompile(`(?s)<sub>(.*?)</sub>`)
	reNbsp = regexp.MustCompile(`&nbsp;|\x{00a0}`)
)

// htmlToMarkdown converts LeetCode problem HTML to markdown, keeping
// superscripts/subscripts readable (10<sup>4</sup> → 10^4).
func htmlToMarkdown(html string) string {
	html = reSup.ReplaceAllString(html, "^$1")
	html = reSub.ReplaceAllString(html, "_$1")
	html = reNbsp.ReplaceAllString(html, " ")
	md, err := htmltomarkdown.ConvertString(html)
	if err != nil {
		return html
	}
	return strings.TrimSpace(md)
}

type mdRenderer struct {
	width int
	r     *glamour.TermRenderer
}

var mdCache = map[int]*mdRenderer{}

func renderMarkdown(md string, width int) []string {
	width = max(10, width)
	mr, ok := mdCache[width]
	if !ok {
		style := styles.TokyoNightStyleConfig
		zero := uint(0)
		style.Document.Margin = &zero
		style.Document.BlockPrefix = ""
		style.Document.BlockSuffix = ""
		r, err := glamour.NewTermRenderer(glamour.WithStyles(style), glamour.WithWordWrap(width))
		if err != nil {
			return strings.Split(md, "\n")
		}
		mr = &mdRenderer{width: width, r: r}
		mdCache[width] = mr
	}
	out, err := mr.r.Render(md)
	if err != nil {
		return strings.Split(md, "\n")
	}
	out = strings.Trim(out, "\n")
	lines := strings.Split(out, "\n")
	// Glamour pads every line to the wrap width with spaces; trim the tails
	// so panes don't paint trailing backgrounds.
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " ")
	}
	return lines
}
