package ui

import (
	"image"
	"image/color"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi/kitty"
)

func TestExtractImages(t *testing.T) {
	html := `<p>a</p><img alt="" src="https://assets.leetcode.com/x.jpg" style="width: 483px; height: 342px;" /><img src='//cdn/y.png'>`
	out, urls, widths := extractImages(html)
	if want := []string{"https://assets.leetcode.com/x.jpg", "https://cdn/y.png"}; strings.Join(urls, " ") != strings.Join(want, " ") {
		t.Fatalf("urls = %v, want %v", urls, want)
	}
	if widths["https://assets.leetcode.com/x.jpg"] != 483 {
		t.Fatalf("width hint = %v", widths)
	}
	if strings.Contains(out, "<img") || !strings.Contains(out, imgMarker+"0") || !strings.Contains(out, imgMarker+"1") {
		t.Fatalf("markers not substituted: %s", out)
	}
}

func TestInvertForDark(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 3, 1))
	img.Set(0, 0, color.White)
	img.Set(1, 0, color.Black)
	img.Set(2, 0, color.RGBA{0xff, 0, 0, 0xff})
	invertForDark(img)
	if c := img.RGBAAt(0, 0); c != (color.RGBA{0x1a, 0x1b, 0x26, 0xff}) {
		t.Errorf("white -> %v, want pane background", c)
	}
	if c := img.RGBAAt(1, 0); c != (color.RGBA{0xc0, 0xca, 0xf5, 0xff}) {
		t.Errorf("black -> %v, want foreground", c)
	}
	if c := img.RGBAAt(2, 0); c.R <= c.G || c.R <= c.B {
		t.Errorf("red lost its hue: %v", c)
	}
}

func TestPlaceholderLines(t *testing.T) {
	lines := placeholderLines(42, imgSize{cols: 3, rows: 2})
	if len(lines) != 2 {
		t.Fatalf("rows = %d", len(lines))
	}
	// Every cell carries explicit row and column diacritics so partially
	// redrawn or clipped rows still resolve to the right image tile.
	want := "\x1b[38;5;42m" + string([]rune{
		kitty.Placeholder, kitty.Diacritic(1), kitty.Diacritic(0),
		kitty.Placeholder, kitty.Diacritic(1), kitty.Diacritic(1),
		kitty.Placeholder, kitty.Diacritic(1), kitty.Diacritic(2),
	}) + "\x1b[0m"
	if lines[1] != want {
		t.Fatalf("row 1 = %q, want %q", lines[1], want)
	}
}
