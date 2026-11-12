package ui

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"image"
	"image/draw"
	_ "image/gif" // register decoders
	_ "image/jpeg"
	"image/png"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"
)

// Inline images use the kitty graphics protocol with Unicode placeholders:
// each image is transmitted once per display size, then drawn by writing
// placeholder cells (U+10EEEE + row/column diacritics, image id in the
// foreground color). The placeholders are ordinary text to the TUI, so images
// scroll, clip and layer like everything else.

const (
	imgMarker    = "LEETBUBIMG"
	kittyQueryID = 31
	maxImageRows = 60
	cssPxPerCell = 8 // LeetCode sizes images in CSS px; ~8px per terminal column
	// Image ids live in the 256-color foreground of placeholder cells. 16-255
	// avoids 0-15, which renderers may rewrite as basic SGR colors (31m etc).
	firstKittyID  = 16
	maxKittyIDs   = 256 - firstKittyID
	imgFetchLimit = 10 << 20
)

var (
	reImg      = regexp.MustCompile(`(?is)<img\b[^>]*>`)
	reImgSrc   = regexp.MustCompile(`(?i)\bsrc\s*=\s*["']([^"']+)["']`)
	reImgWidth = regexp.MustCompile(`(?i)width\s*:\s*(\d+)px`)
)

type imgSize struct{ cols, rows int }

type imageState struct {
	url     string
	cssW    int // display width hint from the HTML, 0 if absent
	path    string
	src     image.Image // decoded original
	pngData []byte      // processed (maybe inverted) PNG sent to the terminal
	err     error
	ids     map[imgSize]int // transmitted kitty image ids per display size
}

type imageMsg struct {
	url  string
	path string
	img  image.Image
	err  error
}

// extractImages replaces <img> tags with marker paragraphs and returns the
// image URLs (in order) with their CSS width hints.
func extractImages(html string) (string, []string, map[string]int) {
	var urls []string
	widths := map[string]int{}
	out := reImg.ReplaceAllStringFunc(html, func(tag string) string {
		m := reImgSrc.FindStringSubmatch(tag)
		if m == nil {
			return ""
		}
		url := m[1]
		if strings.HasPrefix(url, "//") {
			url = "https:" + url
		} else if strings.HasPrefix(url, "/") {
			url = "https://leetcode.com" + url
		}
		if w := reImgWidth.FindStringSubmatch(tag); w != nil {
			widths[url], _ = strconv.Atoi(w[1])
		}
		urls = append(urls, url)
		return fmt.Sprintf("<p>%s%d</p>", imgMarker, len(urls)-1)
	})
	return out, urls, widths
}

func (m *Model) imagesEnabled() bool {
	switch m.cfg.Images {
	case "off":
		return false
	case "on":
		return true
	}
	return m.kittyOK
}

// wrapPassthrough wraps escape sequences for tmux's DCS passthrough.
func wrapPassthrough(seq string) string {
	if os.Getenv("TMUX") == "" {
		return seq
	}
	return "\x1bPtmux;" + strings.ReplaceAll(seq, "\x1b", "\x1b\x1b") + "\x1b\\"
}

// probeTerminal asks whether kitty graphics are supported and for the cell
// pixel size (used for image aspect ratio).
func (m *Model) probeTerminal() tea.Cmd {
	if m.cfg.Images == "off" {
		return nil
	}
	query := ansi.KittyGraphics([]byte("AAAA"), fmt.Sprintf("i=%d", kittyQueryID), "s=1", "v=1", "a=q", "t=d", "f=24")
	return tea.Batch(tea.Raw(wrapPassthrough(query)), tea.Raw("\x1b[16t"))
}

func (m *Model) onTerminalEvent(msg tea.Msg) bool {
	switch msg := msg.(type) {
	case uv.KittyGraphicsEvent:
		if msg.Options.ID == kittyQueryID && bytes.HasPrefix(msg.Payload, []byte("OK")) && !m.kittyOK {
			m.kittyOK = true
			m.imgVersion++
		}
		return true
	case uv.CellSizeEvent:
		if msg.Width > 0 && msg.Height > 0 {
			m.cellAspect = float64(msg.Width) / float64(msg.Height)
			m.imgVersion++
		}
		return true
	}
	return false
}

func (m *Model) fetchImages(urls []string) tea.Cmd {
	var cmds []tea.Cmd
	for _, u := range urls {
		if _, ok := m.images[u]; ok {
			continue
		}
		m.images[u] = &imageState{url: u, cssW: m.imgWidths[u], ids: map[imgSize]int{}}
		dir := filepath.Join(m.paths.CacheDir, "images")
		cmds = append(cmds, func() tea.Msg { return loadImage(u, dir) })
	}
	return tea.Batch(cmds...)
}

func loadImage(url, dir string) tea.Msg {
	sum := sha1.Sum([]byte(url))
	p := filepath.Join(dir, hex.EncodeToString(sum[:8])+strings.ToLower(path.Ext(url)))
	data, err := os.ReadFile(p)
	if err != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		req.Header.Set("User-Agent", "Mozilla/5.0 leetbub")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return imageMsg{url: url, err: err}
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return imageMsg{url: url, err: fmt.Errorf("image: %s", resp.Status)}
		}
		if data, err = io.ReadAll(io.LimitReader(resp.Body, imgFetchLimit)); err != nil {
			return imageMsg{url: url, err: err}
		}
		if err := os.MkdirAll(dir, 0o755); err == nil {
			_ = os.WriteFile(p, data, 0o644)
		}
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	return imageMsg{url: url, path: p, img: img, err: err}
}

func (m *Model) onImage(msg imageMsg) {
	st, ok := m.images[msg.url]
	if !ok {
		return
	}
	st.path, st.src, st.err = msg.path, msg.img, msg.err
	if msg.img != nil {
		st.pngData = m.processImage(msg.img)
	}
	m.imgVersion++
}

// processImage flattens transparency onto white (LeetCode's page color) and,
// unless disabled, recolors the image for the Tokyo Night background.
func (m *Model) processImage(src image.Image) []byte {
	b := src.Bounds()
	flat := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(flat, flat.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(flat, flat.Bounds(), src, b.Min, draw.Over)
	if m.cfg.InvertImages {
		invertForDark(flat)
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, flat)
	return buf.Bytes()
}

// invertForDark maps lightness so white becomes the pane background and black
// becomes the foreground, while keeping each pixel's chroma (hue survives).
func invertForDark(img *image.RGBA) {
	bg := [3]float64{0x1a, 0x1b, 0x26}
	fg := [3]float64{0xc0, 0xca, 0xf5}
	for i := 0; i+3 < len(img.Pix); i += 4 {
		r, g, b := float64(img.Pix[i]), float64(img.Pix[i+1]), float64(img.Pix[i+2])
		y := 0.299*r + 0.587*g + 0.114*b
		t := 1 - y/255
		for c, v := range [3]float64{r, g, b} {
			out := bg[c] + (fg[c]-bg[c])*t + (v - y)
			img.Pix[i+c] = uint8(max(0, min(255, out)))
		}
	}
}

// reprocessImages re-encodes every image (after toggling inversion) and drops
// transmitted ids so they are sent again.
func (m *Model) reprocessImages() {
	for _, st := range m.images {
		if st.src != nil {
			st.pngData = m.processImage(st.src)
		}
		st.ids = map[imgSize]int{}
	}
	m.kittyIDs = nil
	m.imgVersion++
}

// descTextWidth mirrors viewDesc: the width passed to descContent.
func (m *Model) descTextWidth() int {
	r, vis := m.layout()
	if !vis[paneDesc] {
		return 0
	}
	return r[paneDesc].w - 3
}

func (m *Model) imageSize(st *imageState, width int) imgSize {
	b := st.src.Bounds()
	cssW := st.cssW
	if cssW == 0 {
		cssW = b.Dx()
	}
	cols := max(1, min(width-1, (cssW+cssPxPerCell-1)/cssPxPerCell))
	aspect := m.cellAspect
	if aspect <= 0 {
		aspect = 0.5
	}
	rows := int(float64(cols)*aspect*float64(b.Dy())/float64(b.Dx()) + 0.5)
	return imgSize{cols: cols, rows: max(1, min(rows, maxImageRows))}
}

// syncImages transmits images that the description is about to show at a
// size the terminal hasn't seen yet. It runs after every Update so View only
// ever references transmitted image ids.
func (m *Model) syncImages() tea.Cmd {
	if !m.imagesEnabled() || len(m.qImages) == 0 {
		return nil
	}
	width := m.descTextWidth()
	if width <= 0 {
		return nil
	}
	var b strings.Builder
	for _, u := range m.qImages {
		st := m.images[u]
		if st == nil || st.pngData == nil {
			continue
		}
		sz := m.imageSize(st, width)
		if _, ok := st.ids[sz]; ok {
			continue
		}
		id := m.allocKittyID()
		st.ids[sz] = id
		b.WriteString(transmitImage(st.pngData, id, sz))
		m.imgVersion++
	}
	if b.Len() == 0 {
		return nil
	}
	return tea.Raw(b.String())
}

// allocKittyID hands out 8-bit image ids (they survive 256-color downsampling
// of the foreground color), recycling the oldest when exhausted.
func (m *Model) allocKittyID() int {
	var id int
	if len(m.kittyIDs) < maxKittyIDs {
		id = len(m.kittyIDs) + firstKittyID
	} else {
		id = m.kittyIDs[0]
		m.kittyIDs = m.kittyIDs[1:]
		for _, st := range m.images {
			for sz, v := range st.ids {
				if v == id {
					delete(st.ids, sz)
				}
			}
		}
	}
	m.kittyIDs = append(m.kittyIDs, id)
	return id
}

// transmitImage sends PNG data and creates a virtual placement of cols×rows.
// Re-using an id replaces the previous image.
func transmitImage(data []byte, id int, sz imgSize) string {
	enc := base64.StdEncoding.EncodeToString(data)
	var b strings.Builder
	for i := 0; i < len(enc); i += kitty.MaxChunkSize {
		chunk := enc[i:min(len(enc), i+kitty.MaxChunkSize)]
		more := "m=1"
		if i+kitty.MaxChunkSize >= len(enc) {
			more = "m=0"
		}
		var seq string
		if i == 0 {
			seq = ansi.KittyGraphics([]byte(chunk), "a=T", "f=100", "t=d", "q=2", "U=1",
				fmt.Sprintf("i=%d", id), fmt.Sprintf("c=%d", sz.cols), fmt.Sprintf("r=%d", sz.rows), more)
		} else {
			seq = ansi.KittyGraphics([]byte(chunk), "q=2", more)
		}
		b.WriteString(wrapPassthrough(seq))
	}
	return b.String()
}

// deleteImages frees every image leetbub transmitted (on quit).
func (m *Model) deleteImages() tea.Cmd {
	if len(m.kittyIDs) == 0 {
		return nil
	}
	var b strings.Builder
	for _, id := range m.kittyIDs {
		b.WriteString(wrapPassthrough(ansi.KittyGraphics(nil, "a=d", "d=I", fmt.Sprintf("i=%d", id), "q=2")))
	}
	return tea.Raw(b.String())
}

// placeholderLines draws an image as rows of Unicode placeholder cells.
func placeholderLines(id int, sz imgSize) []string {
	lines := make([]string, sz.rows)
	for r := range sz.rows {
		var b strings.Builder
		fmt.Fprintf(&b, "\x1b[38;5;%dm", id)
		for c := range sz.cols {
			b.WriteRune(kitty.Placeholder)
			b.WriteRune(kitty.Diacritic(r))
			b.WriteRune(kitty.Diacritic(c))
		}
		b.WriteString("\x1b[0m")
		lines[r] = b.String()
	}
	return lines
}

// imageLines renders marker n of the current description at width.
func (m *Model) imageLines(n, width int) []string {
	if n < 0 || n >= len(m.qImages) {
		return nil
	}
	st := m.images[m.qImages[n]]
	name := path.Base(m.qImages[n])
	switch {
	case st == nil || (st.src == nil && st.err == nil):
		return []string{sDim.Render("▣ " + m.spinner() + " loading " + name + "…")}
	case st.err != nil:
		return []string{sDim.Render("▣ " + name + " (" + st.err.Error() + ") — I to open")}
	case m.imagesEnabled():
		sz := m.imageSize(st, width)
		if id, ok := st.ids[sz]; ok {
			return placeholderLines(id, sz)
		}
	}
	return []string{sOrange.Render("▣ ") + sFg.Render(name) + sDim.Render(" — I to open")}
}

// spliceImages replaces marker lines in rendered markdown with images.
func (m *Model) spliceImages(lines []string, width int) []string {
	if len(m.qImages) == 0 {
		return lines
	}
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		plain := ansi.Strip(l)
		i := strings.Index(plain, imgMarker)
		if i < 0 {
			out = append(out, l)
			continue
		}
		n, _ := strconv.Atoi(strings.TrimRightFunc(plain[i+len(imgMarker):], func(r rune) bool { return r < '0' || r > '9' }))
		out = append(out, m.imageLines(n, width)...)
	}
	return out
}

// openImage opens a problem image in the system viewer (Preview on macOS).
func (m *Model) openImage() tea.Cmd {
	if len(m.qImages) == 0 {
		return m.notify("info", "this problem has no images")
	}
	open := func(m *Model, url string) tea.Cmd {
		target := url
		if st := m.images[url]; st != nil && st.path != "" {
			target = st.path
		}
		if err := openURL(target); err != nil {
			return m.notifyErr("open image", err)
		}
		return nil
	}
	if len(m.qImages) == 1 {
		return open(m, m.qImages[0])
	}
	items := make([]pickItem, len(m.qImages))
	for i, u := range m.qImages {
		items[i] = pickItem{label: fmt.Sprintf("Image %d: %s", i+1, path.Base(u)), value: u}
	}
	m.overlay = newPicker("Open image", items, "", func(m *Model, it pickItem) tea.Cmd { return open(m, it.value) })
	return nil
}
