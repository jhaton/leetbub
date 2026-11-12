package editor

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/alecthomas/chroma/v2"
)

type rgb [3]uint8

type cellStyle struct {
	fg     rgb
	hasFg  bool
	bold   bool
	italic bool
}

var (
	colCursorLine = rgb{0x29, 0x2e, 0x42}
	colVisual     = rgb{0x28, 0x34, 0x57} // tokyonight bg_visual
	colLineNr     = rgb{0x3b, 0x42, 0x61}
	colLineNrCur  = rgb{0xff, 0x9e, 0x64}
	colCursorN    = rgb{0xc0, 0xca, 0xf5}
	colCursorI    = rgb{0x9e, 0xce, 0x6a}
	colCursorFg   = rgb{0x1a, 0x1b, 0x26}
	colText       = rgb{0xc0, 0xca, 0xf5}
)

func (e *Editor) highlight() {
	if e.hlVer == e.version {
		return
	}
	e.hlVer = e.version
	e.hl = make([][]cellStyle, len(e.lines))
	for i, l := range e.lines {
		e.hl[i] = make([]cellStyle, len(l))
	}
	if e.lexer == nil || e.style == nil {
		return
	}
	it, err := e.lexer.Tokenise(nil, e.Text())
	if err != nil {
		return
	}
	row, col := 0, 0
	for tok := it(); tok != chroma.EOF; tok = it() {
		entry := e.style.Get(tok.Type)
		cs := cellStyle{bold: entry.Bold == chroma.Yes, italic: entry.Italic == chroma.Yes}
		if entry.Colour.IsSet() {
			cs.fg = rgb{entry.Colour.Red(), entry.Colour.Green(), entry.Colour.Blue()}
			cs.hasFg = true
		}
		for _, r := range tok.Value {
			if r == '\n' {
				row++
				col = 0
				continue
			}
			if row < len(e.hl) && col < len(e.hl[row]) {
				e.hl[row][col] = cs
			}
			col++
		}
	}
}

type cell struct {
	r      rune
	st     cellStyle
	cursor bool
	sel    bool
}

func displayCol(l []rune, col int) int {
	dc := 0
	for i := 0; i < col && i < len(l); i++ {
		if l[i] == '\t' {
			dc += tabWidth - dc%tabWidth
		} else {
			dc++
		}
	}
	return dc
}

// View renders the buffer into exactly h lines of width w.
func (e *Editor) View(w, h int, focused bool) string {
	if w <= 0 || h <= 0 {
		return ""
	}
	e.lastH = h
	e.highlight()

	gutter := 0
	if e.ShowNumbers {
		gutter = max(3, len(strconv.Itoa(len(e.lines)))) + 1
	}
	tw := max(1, w-gutter)

	// Vertical scroll with a small scrolloff.
	so := min(4, (h-1)/2)
	if e.row < e.top+so {
		e.top = max(0, e.row-so)
	}
	if e.row > e.top+h-1-so {
		e.top = e.row - (h - 1 - so)
	}
	e.top = clamp(e.top, 0, max(0, len(e.lines)-1))

	cur := displayCol(e.lines[e.row], e.col)
	if cur < e.left {
		e.left = cur
	}
	if cur >= e.left+tw {
		e.left = cur - tw + 1
	}

	var b strings.Builder
	for y := range h {
		if y > 0 {
			b.WriteByte('\n')
		}
		row := e.top + y
		if row >= len(e.lines) {
			b.WriteString(strings.Repeat(" ", w))
			continue
		}
		isCur := row == e.row && focused
		if e.ShowNumbers {
			num := row + 1
			numStr := ""
			fg := colLineNr
			if e.RelNumbers && row != e.row {
				num = abs(row - e.row)
			}
			if row == e.row {
				fg = colLineNrCur
				numStr = fmt.Sprintf("%-*d ", gutter-1, num)
			} else {
				numStr = fmt.Sprintf("%*d ", gutter-1, num)
			}
			b.WriteString(sgr(&fg, nil, false, false))
			b.WriteString(numStr)
			b.WriteString("\x1b[0m")
		}
		b.WriteString(e.renderLine(row, tw, isCur, focused))
	}
	return b.String()
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func (e *Editor) renderLine(row, tw int, isCur, focused bool) string {
	l := e.lines[row]
	visual := e.mode == Visual || e.mode == VisualLine
	sr, sc, er, ec := 0, 0, -1, 0
	if visual {
		sr, sc, er, ec = e.selection()
	}
	inRows := row >= sr && row <= er
	selected := func(i int) bool {
		if !inRows {
			return false
		}
		return e.mode == VisualLine || ((row > sr || i >= sc) && (row < er || i < ec))
	}
	cells := make([]cell, 0, len(l)+1)
	for i, r := range l {
		st := cellStyle{}
		if row < len(e.hl) && i < len(e.hl[row]) {
			st = e.hl[row][i]
		}
		isCursor := focused && row == e.row && i == e.col
		sel := selected(i)
		if r == '\t' {
			n := tabWidth - len(cells)%tabWidth
			for k := range n {
				cells = append(cells, cell{r: ' ', st: st, cursor: isCursor && k == 0, sel: sel})
			}
			continue
		}
		if r < 0x20 || r == 0x7f {
			r = '?'
		}
		cells = append(cells, cell{r: r, st: st, cursor: isCursor, sel: sel})
	}
	if focused && row == e.row && e.col >= len(l) {
		cells = append(cells, cell{r: ' ', cursor: true})
	} else if inRows && (e.mode == VisualLine || row < er) {
		cells = append(cells, cell{r: ' ', sel: true}) // the selected line break
	}
	start := min(e.left, len(cells))
	end := min(len(cells), e.left+tw)
	vis := cells[start:end]

	var bg *rgb
	if isCur {
		c := colCursorLine
		bg = &c
	}
	var b strings.Builder
	var prev string
	for _, c := range vis {
		var code string
		if c.cursor {
			cc := colCursorN
			if e.mode == Insert {
				cc = colCursorI
			}
			fg := colCursorFg
			code = sgr(&fg, &cc, false, false)
		} else {
			fg := colText
			if c.st.hasFg {
				fg = c.st.fg
			}
			cellBg := bg
			if c.sel {
				v := colVisual
				cellBg = &v
			}
			code = sgr(&fg, cellBg, c.st.bold, c.st.italic)
		}
		if code != prev {
			b.WriteString("\x1b[0m")
			b.WriteString(code)
			prev = code
		}
		b.WriteRune(c.r)
	}
	if pad := tw - len(vis); pad > 0 {
		b.WriteString("\x1b[0m")
		if bg != nil {
			b.WriteString(sgr(nil, bg, false, false))
		}
		b.WriteString(strings.Repeat(" ", pad))
	}
	b.WriteString("\x1b[0m")
	return b.String()
}

func sgr(fg, bg *rgb, bold, italic bool) string {
	var b strings.Builder
	b.WriteString("\x1b[")
	parts := make([]string, 0, 4)
	if bold {
		parts = append(parts, "1")
	}
	if italic {
		parts = append(parts, "3")
	}
	if fg != nil {
		parts = append(parts, fmt.Sprintf("38;2;%d;%d;%d", fg[0], fg[1], fg[2]))
	}
	if bg != nil {
		parts = append(parts, fmt.Sprintf("48;2;%d;%d;%d", bg[0], bg[1], bg[2]))
	}
	if len(parts) == 0 {
		return ""
	}
	b.WriteString(strings.Join(parts, ";"))
	b.WriteByte('m')
	return b.String()
}
