// Package editor is a small modal (vim-like) code editor widget with chroma
// syntax highlighting, relative line numbers and undo.
package editor

import (
	"strconv"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/alecthomas/chroma/v2/styles"
)

type Mode int

const (
	Normal Mode = iota
	Insert
)

const tabWidth = 4

type snapshot struct {
	lines    [][]rune
	row, col int
}

type Editor struct {
	lines    [][]rune
	row, col int
	wantCol  int
	top      int
	left     int
	mode     Mode
	pending  string
	count    int
	reg      []string
	regLine  bool
	undo     []snapshot
	redo     []snapshot
	lastH    int
	version  int
	hlVer    int
	hl       [][]cellStyle
	lexer    chroma.Lexer
	style    *chroma.Style
	inInsert bool // an undo snapshot was taken for the current insert session

	Indent      string
	RelNumbers  bool
	ShowNumbers bool
	// AutoPairs inserts closing brackets/quotes and skips over typed closers
	// (like LazyVim's mini.pairs).
	AutoPairs bool
}

func New() *Editor {
	return &Editor{
		lines:       [][]rune{{}},
		Indent:      "    ",
		RelNumbers:  true,
		ShowNumbers: true,
		AutoPairs:   true,
		hlVer:       -1,
		style:       styles.Get("tokyonight-night"),
	}
}

// ---- content ----

func splitLines(s string) [][]rune {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	parts := strings.Split(s, "\n")
	out := make([][]rune, len(parts))
	for i, p := range parts {
		out[i] = []rune(p)
	}
	return out
}

// SetText replaces the buffer and clears undo history.
func (e *Editor) SetText(s string) {
	e.lines = splitLines(s)
	e.row, e.col, e.top, e.left, e.wantCol = 0, 0, 0, 0, 0
	e.undo, e.redo = nil, nil
	e.mode = Normal
	e.pending, e.count = "", 0
	e.detectIndent()
	e.changed()
}

// ReplaceText replaces the buffer as an undoable edit.
func (e *Editor) ReplaceText(s string) {
	e.pushUndo()
	e.lines = splitLines(s)
	e.clampCursor()
	e.changed()
}

func (e *Editor) Text() string {
	parts := make([]string, len(e.lines))
	for i, l := range e.lines {
		parts[i] = string(l)
	}
	return strings.Join(parts, "\n")
}

func (e *Editor) detectIndent() {
	for _, l := range e.lines {
		if len(l) > 0 && l[0] == '\t' {
			e.Indent = "\t"
			return
		}
	}
	e.Indent = "    "
}

// SetLexer selects the chroma lexer by name ("" disables highlighting).
func (e *Editor) SetLexer(name string) {
	e.lexer = nil
	if name != "" {
		if l := lexers.Get(name); l != nil {
			e.lexer = chroma.Coalesce(l)
		}
	}
	e.hlVer = -1
}

func (e *Editor) Mode() Mode   { return e.mode }
func (e *Editor) Version() int { return e.version }
func (e *Editor) Pending() string {
	p := e.pending
	if e.count > 0 {
		p = strconv.Itoa(e.count) + p
	}
	return p
}

// Cursor returns the 1-based line and column.
func (e *Editor) Cursor() (int, int) { return e.row + 1, e.col + 1 }
func (e *Editor) LineCount() int     { return len(e.lines) }

func (e *Editor) EnterInsert() {
	if e.mode != Insert {
		e.beginInsert()
	}
}

func (e *Editor) ExitInsert() {
	if e.mode == Insert {
		e.mode = Normal
		e.inInsert = false
		if e.col > 0 {
			e.col--
		}
		e.clampCursor()
	}
}

func (e *Editor) changed() { e.version++ }

func (e *Editor) pushUndo() {
	cp := make([][]rune, len(e.lines))
	for i, l := range e.lines {
		cp[i] = append([]rune(nil), l...)
	}
	e.undo = append(e.undo, snapshot{cp, e.row, e.col})
	if len(e.undo) > 500 {
		e.undo = e.undo[1:]
	}
	e.redo = nil
}

func (e *Editor) restore(from, to *[]snapshot) {
	if len(*from) == 0 {
		return
	}
	cp := make([][]rune, len(e.lines))
	copy(cp, e.lines)
	*to = append(*to, snapshot{cp, e.row, e.col})
	s := (*from)[len(*from)-1]
	*from = (*from)[:len(*from)-1]
	e.lines, e.row, e.col = s.lines, s.row, s.col
	e.clampCursor()
	e.changed()
}

func (e *Editor) Undo() { e.restore(&e.undo, &e.redo) }
func (e *Editor) Redo() { e.restore(&e.redo, &e.undo) }

func (e *Editor) maxCol() int {
	n := len(e.lines[e.row])
	if e.mode == Insert {
		return n
	}
	return max(0, n-1)
}

func (e *Editor) clampCursor() {
	if len(e.lines) == 0 {
		e.lines = [][]rune{{}}
	}
	e.row = clamp(e.row, 0, len(e.lines)-1)
	e.col = clamp(e.col, 0, e.maxCol())
}

func clamp(v, lo, hi int) int {
	if hi < lo {
		return lo
	}
	return min(max(v, lo), hi)
}

// ---- key handling ----

// HandleKey processes a key press. It returns false when the key is not an
// editor command so the caller can treat it as a global binding.
func (e *Editor) HandleKey(k tea.KeyPressMsg) bool {
	if e.mode == Insert {
		e.handleInsert(k)
		return true
	}
	return e.handleNormal(k)
}

// InsertText inserts (pasted) text at the cursor.
func (e *Editor) InsertText(s string) {
	if !e.inInsert {
		e.pushUndo()
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	parts := strings.Split(s, "\n")
	line := e.lines[e.row]
	col := min(e.col, len(line))
	if e.mode == Normal && len(line) > 0 {
		col = min(col+1, len(line))
	}
	head := append([]rune(nil), line[:col]...)
	tail := append([]rune(nil), line[col:]...)
	if len(parts) == 1 {
		e.lines[e.row] = append(append(head, []rune(parts[0])...), tail...)
		e.col = col + len([]rune(parts[0]))
	} else {
		newLines := make([][]rune, 0, len(parts))
		newLines = append(newLines, append(head, []rune(parts[0])...))
		for _, p := range parts[1 : len(parts)-1] {
			newLines = append(newLines, []rune(p))
		}
		last := []rune(parts[len(parts)-1])
		newLines = append(newLines, append(append([]rune(nil), last...), tail...))
		e.lines = append(e.lines[:e.row], append(newLines, e.lines[e.row+1:]...)...)
		e.row += len(parts) - 1
		e.col = len(last)
	}
	if e.mode == Normal {
		e.col = max(0, e.col-1)
	}
	e.clampCursor()
	e.changed()
}

func (e *Editor) beginInsert() {
	e.mode = Insert
	if !e.inInsert {
		e.pushUndo()
		e.inInsert = true
	}
}

func (e *Editor) handleInsert(k tea.KeyPressMsg) {
	line := e.lines[e.row]
	switch k.String() {
	case "esc", "ctrl+c", "ctrl+[":
		e.ExitInsert()
		return
	case "enter", "ctrl+j", "ctrl+m":
		e.newline()
	case "backspace", "ctrl+h":
		e.backspace()
	case "delete":
		if e.col < len(line) {
			e.lines[e.row] = append(line[:e.col:e.col], line[e.col+1:]...)
		} else if e.row < len(e.lines)-1 {
			e.lines[e.row] = append(line, e.lines[e.row+1]...)
			e.lines = append(e.lines[:e.row+1], e.lines[e.row+2:]...)
		}
	case "tab":
		e.insertRunes([]rune(e.Indent))
	case "left":
		e.col = max(0, e.col-1)
		return
	case "right":
		e.col = min(len(line), e.col+1)
		return
	case "up":
		e.moveVert(-1)
		return
	case "down":
		e.moveVert(1)
		return
	case "home":
		e.col = 0
		return
	case "end":
		e.col = len(line)
		return
	case "ctrl+w":
		start := wordStartBefore(line, e.col)
		e.lines[e.row] = append(line[:start:start], line[e.col:]...)
		e.col = start
	case "ctrl+u":
		e.lines[e.row] = append([]rune(nil), line[e.col:]...)
		e.col = 0
	default:
		if k.Text == "" {
			return
		}
		r := []rune(k.Text)
		if len(r) == 1 && e.AutoPairs && e.typePair(r[0]) {
			break
		}
		e.insertRunes(r)
		if len(r) == 1 && strings.ContainsRune("}])", r[0]) {
			e.autoDedent()
		}
	}
	e.wantCol = e.col
	e.changed()
}

func (e *Editor) insertRunes(r []rune) {
	line := e.lines[e.row]
	nl := make([]rune, 0, len(line)+len(r))
	nl = append(nl, line[:e.col]...)
	nl = append(nl, r...)
	nl = append(nl, line[e.col:]...)
	e.lines[e.row] = nl
	e.col += len(r)
}

var pairs = map[rune]rune{'(': ')', '[': ']', '{': '}', '"': '"', '\'': '\'', '`': '`'}

func isWord(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

// typePair handles auto-pairing for a typed rune. It returns false when the
// rune should be inserted normally.
func (e *Editor) typePair(r rune) bool {
	line := e.lines[e.row]
	var prev, next rune
	if e.col > 0 {
		prev = line[e.col-1]
	}
	if e.col < len(line) {
		next = line[e.col]
	}
	// Typing a closer (or closing quote) in front of the same char steps over it.
	if next == r && strings.ContainsRune(")]}\"'`", r) {
		e.col++
		return true
	}
	closer, ok := pairs[r]
	if !ok || isWord(next) || prev == '\\' {
		return false
	}
	// Quotes: don't pair after a word char (apostrophes: "don't") or a quote ('''/""").
	if closer == r && (isWord(prev) || prev == r) {
		return false
	}
	e.insertRunes([]rune{r, closer})
	e.col--
	return true
}

func leadingWS(l []rune) []rune {
	i := 0
	for i < len(l) && (l[i] == ' ' || l[i] == '\t') {
		i++
	}
	return l[:i]
}

func (e *Editor) opensBlock(l []rune) bool {
	t := strings.TrimRight(string(l), " \t")
	return strings.HasSuffix(t, ":") || strings.HasSuffix(t, "{") || strings.HasSuffix(t, "(") || strings.HasSuffix(t, "[")
}

func (e *Editor) newline() {
	line := e.lines[e.row]
	head := append([]rune(nil), line[:e.col]...)
	tail := append([]rune(nil), line[e.col:]...)
	indent := append([]rune(nil), leadingWS(head)...)
	if e.opensBlock(head) {
		indent = append(indent, []rune(e.Indent)...)
	}
	tail = []rune(strings.TrimLeft(string(tail), " \t"))
	e.lines[e.row] = head
	newLine := append(append([]rune(nil), indent...), tail...)
	e.lines = append(e.lines[:e.row+1], append([][]rune{newLine}, e.lines[e.row+1:]...)...)
	// Splitting "{|}" puts the closer on its own line.
	if len(tail) > 0 && strings.ContainsRune("}])", tail[0]) && e.opensBlock(head) {
		closer := append(append([]rune(nil), leadingWS(head)...), tail...)
		e.lines[e.row+1] = append([]rune(nil), indent...)
		e.lines = append(e.lines[:e.row+2], append([][]rune{closer}, e.lines[e.row+2:]...)...)
	}
	e.row++
	e.col = len(indent)
}

func (e *Editor) backspace() {
	line := e.lines[e.row]
	if e.col == 0 {
		if e.row == 0 {
			return
		}
		prev := e.lines[e.row-1]
		e.col = len(prev)
		e.lines[e.row-1] = append(prev, line...)
		e.lines = append(e.lines[:e.row], e.lines[e.row+1:]...)
		e.row--
		return
	}
	// Deleting the opener of an empty auto-pair removes both halves.
	if e.AutoPairs && e.col < len(line) && pairs[line[e.col-1]] == line[e.col] {
		e.lines[e.row] = append(line[:e.col-1:e.col-1], line[e.col+1:]...)
		e.col--
		return
	}
	n := 1
	if e.Indent != "\t" && strings.TrimLeft(string(line[:e.col]), " ") == "" {
		w := len(e.Indent)
		if r := e.col % w; r != 0 {
			n = r
		} else {
			n = w
		}
	}
	e.lines[e.row] = append(line[:e.col-n:e.col-n], line[e.col:]...)
	e.col -= n
}

func (e *Editor) autoDedent() {
	line := e.lines[e.row]
	if strings.TrimSpace(string(line[:e.col-1])) != "" {
		return
	}
	ws := leadingWS(line)
	cut := min(len([]rune(e.Indent)), len(ws))
	if cut == 0 {
		return
	}
	e.lines[e.row] = line[cut:]
	e.col -= cut
}

func (e *Editor) moveVert(n int) {
	e.row = clamp(e.row+n, 0, len(e.lines)-1)
	e.col = clamp(e.wantCol, 0, e.maxCol())
}

func (e *Editor) takeCount() int {
	n := e.count
	e.count = 0
	if n <= 0 {
		return 1
	}
	return n
}

func (e *Editor) handleNormal(k tea.KeyPressMsg) bool {
	s := k.String()
	if s == "esc" {
		consumed := e.pending != "" || e.count > 0
		e.pending, e.count = "", 0
		return consumed
	}
	if e.pending != "" {
		e.handlePending(s, k.Text)
		return true
	}
	if len(s) == 1 && s[0] >= '0' && s[0] <= '9' && (s != "0" || e.count > 0) {
		e.count = e.count*10 + int(s[0]-'0')
		return true
	}

	line := e.lines[e.row]
	switch s {
	case "h", "left", "backspace":
		e.col = max(0, e.col-e.takeCount())
	case "l", "right":
		e.col = min(e.maxCol(), e.col+e.takeCount())
	case "j", "down":
		e.moveVert(e.takeCount())
		return true
	case "k", "up":
		e.moveVert(-e.takeCount())
		return true
	case "ctrl+d":
		e.count = 0
		e.moveVert(max(1, e.lastH/2))
		e.top = clamp(e.top+max(1, e.lastH/2), 0, max(0, len(e.lines)-1))
		return true
	case "ctrl+u":
		e.count = 0
		e.moveVert(-max(1, e.lastH/2))
		e.top = max(0, e.top-max(1, e.lastH/2))
		return true
	case "w":
		for range e.takeCount() {
			e.row, e.col = e.nextWord(e.row, e.col)
		}
	case "b":
		for range e.takeCount() {
			e.row, e.col = e.prevWord(e.row, e.col)
		}
	case "e":
		for range e.takeCount() {
			e.row, e.col = e.wordEnd(e.row, e.col)
		}
	case "0", "home":
		e.col = 0
	case "^":
		e.col = len(leadingWS(line))
	case "$", "end":
		e.col = e.maxCol()
	case "G":
		if e.count > 0 {
			e.row = clamp(e.count-1, 0, len(e.lines)-1)
		} else {
			e.row = len(e.lines) - 1
		}
		e.count = 0
		e.col = len(leadingWS(e.lines[e.row]))
	case "%":
		e.matchBracket()
	case "g", "d", "c", "y", ">", "<", "r":
		e.pending = s
		return true
	case "i":
		e.beginInsert()
	case "a":
		e.beginInsert()
		e.col = min(len(line), e.col+1)
	case "I":
		e.beginInsert()
		e.col = len(leadingWS(line))
	case "A":
		e.beginInsert()
		e.col = len(line)
	case "o", "O":
		e.beginInsert()
		indent := append([]rune(nil), leadingWS(line)...)
		at := e.row
		if s == "o" {
			if e.opensBlock(line) {
				indent = append(indent, []rune(e.Indent)...)
			}
			at = e.row + 1
		}
		e.lines = append(e.lines[:at], append([][]rune{indent}, e.lines[at:]...)...)
		e.row, e.col = at, len(indent)
		e.changed()
	case "x", "delete":
		if len(line) == 0 {
			break
		}
		e.pushUndo()
		n := min(e.takeCount(), len(line)-e.col)
		e.setReg([]string{string(line[e.col : e.col+n])}, false)
		e.lines[e.row] = append(line[:e.col:e.col], line[e.col+n:]...)
		e.changed()
	case "X":
		if e.col == 0 {
			break
		}
		e.pushUndo()
		n := min(e.takeCount(), e.col)
		e.setReg([]string{string(line[e.col-n : e.col])}, false)
		e.lines[e.row] = append(line[:e.col-n:e.col-n], line[e.col:]...)
		e.col -= n
		e.changed()
	case "s":
		e.pushUndo()
		if len(line) > 0 {
			e.lines[e.row] = append(line[:e.col:e.col], line[e.col+1:]...)
		}
		e.inInsert = true
		e.mode = Insert
		e.changed()
	case "S":
		e.changeLines(1)
	case "D":
		e.pushUndo()
		e.deleteToEOL()
		e.changed()
	case "C":
		e.pushUndo()
		e.deleteToEOL()
		e.inInsert = true
		e.mode = Insert
		e.col = len(e.lines[e.row])
		e.changed()
	case "Y":
		e.yankLines(e.row, e.takeCount())
	case "p", "P":
		e.paste(s == "p")
	case "J":
		if e.row < len(e.lines)-1 {
			e.pushUndo()
			next := strings.TrimLeft(string(e.lines[e.row+1]), " \t")
			cur := strings.TrimRight(string(line), " \t")
			e.col = len([]rune(cur))
			if next != "" {
				cur += " "
			}
			e.lines[e.row] = []rune(cur + next)
			e.lines = append(e.lines[:e.row+1], e.lines[e.row+2:]...)
			e.changed()
		}
	case "u":
		e.Undo()
	case "ctrl+r":
		e.Redo()
	default:
		e.count = 0
		return false
	}
	e.count = 0
	e.clampCursor()
	e.wantCol = e.col
	return true
}

func (e *Editor) handlePending(s, text string) {
	op := e.pending
	e.pending = ""
	n := e.takeCount()
	switch op {
	case "r":
		if text != "" && len(e.lines[e.row]) > 0 {
			e.pushUndo()
			e.lines[e.row][e.col] = []rune(text)[0]
			e.changed()
		}
	case "g":
		if s == "g" {
			e.row = 0
			if n > 1 {
				e.row = clamp(n-1, 0, len(e.lines)-1)
			}
			e.col = len(leadingWS(e.lines[e.row]))
		}
	case ">", "<":
		if s == op {
			e.pushUndo()
			for i := e.row; i < min(len(e.lines), e.row+n); i++ {
				if op == ">" {
					if len(e.lines[i]) > 0 {
						e.lines[i] = append([]rune(e.Indent), e.lines[i]...)
					}
				} else {
					ws := leadingWS(e.lines[i])
					e.lines[i] = e.lines[i][min(len(ws), len([]rune(e.Indent))):]
				}
			}
			e.col = len(leadingWS(e.lines[e.row]))
			e.changed()
		}
	case "d", "c", "y":
		e.operator(op, s, n)
	}
	e.clampCursor()
	e.wantCol = e.col
}

func (e *Editor) operator(op, motion string, n int) {
	line := e.lines[e.row]
	switch motion {
	case op: // dd, cc, yy
		switch op {
		case "d":
			e.pushUndo()
			e.yankLines(e.row, n)
			end := min(len(e.lines), e.row+n)
			e.lines = append(e.lines[:e.row], e.lines[end:]...)
			if len(e.lines) == 0 {
				e.lines = [][]rune{{}}
			}
			e.row = min(e.row, len(e.lines)-1)
			e.col = len(leadingWS(e.lines[e.row]))
			e.changed()
		case "c":
			e.changeLines(n)
		case "y":
			e.yankLines(e.row, n)
		}
	case "j", "k":
		start := e.row
		if motion == "k" {
			start = max(0, e.row-n)
		}
		count := min(n+1, len(e.lines)-start)
		if op == "y" {
			e.yankLines(start, count)
			return
		}
		e.pushUndo()
		e.yankLines(start, count)
		e.lines = append(e.lines[:start], e.lines[start+count:]...)
		if len(e.lines) == 0 {
			e.lines = [][]rune{{}}
		}
		e.row = min(start, len(e.lines)-1)
		e.changed()
		if op == "c" {
			e.lines = append(e.lines[:e.row], append([][]rune{{}}, e.lines[e.row:]...)...)
			e.col = 0
			e.inInsert = true
			e.mode = Insert
		}
	case "w", "e", "$", "b", "0", "^":
		var start, end int // [start, end) within the current line
		switch motion {
		case "w", "e":
			start, end = e.col, e.col
			for range n {
				if op == "c" || motion == "e" {
					end = wordEndInLine(line, end) + 1
				} else {
					end = wordForwardInLine(line, end)
				}
			}
		case "$":
			start, end = e.col, len(line)
		case "b":
			start, end = e.col, e.col
			for range n {
				start = wordStartBefore(line, start)
			}
		case "0":
			start, end = 0, e.col
		case "^":
			start, end = min(len(leadingWS(line)), e.col), e.col
		}
		end = min(end, len(line))
		if start >= end && op != "c" {
			return
		}
		e.setReg([]string{string(line[start:end])}, false)
		if op == "y" {
			return
		}
		e.pushUndo()
		e.lines[e.row] = append(line[:start:start], line[end:]...)
		e.col = start
		e.changed()
		if op == "c" {
			e.inInsert = true
			e.mode = Insert
		}
	}
}

func (e *Editor) changeLines(n int) {
	e.pushUndo()
	e.yankLines(e.row, n)
	indent := append([]rune(nil), leadingWS(e.lines[e.row])...)
	end := min(len(e.lines), e.row+n)
	e.lines = append(e.lines[:e.row], append([][]rune{indent}, e.lines[end:]...)...)
	e.col = len(indent)
	e.inInsert = true
	e.mode = Insert
	e.changed()
}

func (e *Editor) deleteToEOL() {
	line := e.lines[e.row]
	if e.col < len(line) {
		e.setReg([]string{string(line[e.col:])}, false)
		e.lines[e.row] = line[:e.col:e.col]
	}
}

func (e *Editor) setReg(lines []string, linewise bool) {
	e.reg, e.regLine = lines, linewise
}

func (e *Editor) yankLines(from, n int) {
	end := min(len(e.lines), from+n)
	out := make([]string, 0, end-from)
	for _, l := range e.lines[from:end] {
		out = append(out, string(l))
	}
	e.setReg(out, true)
}

func (e *Editor) paste(after bool) {
	if len(e.reg) == 0 {
		return
	}
	e.pushUndo()
	if e.regLine {
		at := e.row
		if after {
			at++
		}
		ins := make([][]rune, len(e.reg))
		for i, s := range e.reg {
			ins[i] = []rune(s)
		}
		e.lines = append(e.lines[:at], append(ins, e.lines[at:]...)...)
		e.row = at
		e.col = len(leadingWS(e.lines[at]))
	} else {
		line := e.lines[e.row]
		at := e.col
		if after && len(line) > 0 {
			at++
		}
		r := []rune(e.reg[0])
		nl := append(append(append([]rune(nil), line[:at]...), r...), line[at:]...)
		e.lines[e.row] = nl
		e.col = at + len(r) - 1
	}
	e.changed()
}

// ---- word motions ----

func class(r rune) int {
	switch {
	case unicode.IsSpace(r):
		return 0
	case r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r):
		return 1
	default:
		return 2
	}
}

func wordForwardInLine(l []rune, i int) int {
	if i >= len(l) {
		return len(l)
	}
	c := class(l[i])
	for i < len(l) && class(l[i]) == c && c != 0 {
		i++
	}
	for i < len(l) && class(l[i]) == 0 {
		i++
	}
	return i
}

func wordEndInLine(l []rune, i int) int {
	if len(l) == 0 {
		return 0
	}
	i = min(i, len(l)-1)
	for i < len(l)-1 && class(l[i]) == 0 {
		i++
	}
	c := class(l[i])
	for i < len(l)-1 && class(l[i+1]) == c {
		i++
	}
	return i
}

func wordStartBefore(l []rune, i int) int {
	i = min(i, len(l))
	for i > 0 && class(l[i-1]) == 0 {
		i--
	}
	if i == 0 {
		return 0
	}
	c := class(l[i-1])
	for i > 0 && class(l[i-1]) == c {
		i--
	}
	return i
}

func (e *Editor) nextWord(row, col int) (int, int) {
	l := e.lines[row]
	nc := wordForwardInLine(l, col)
	if nc < len(l) {
		return row, nc
	}
	for row < len(e.lines)-1 {
		row++
		l = e.lines[row]
		if len(l) == 0 {
			return row, 0
		}
		ws := len(leadingWS(l))
		if ws < len(l) {
			return row, ws
		}
	}
	return row, max(0, len(e.lines[row])-1)
}

func (e *Editor) prevWord(row, col int) (int, int) {
	l := e.lines[row]
	if col > 0 && strings.TrimSpace(string(l[:col])) != "" {
		return row, wordStartBefore(l, col)
	}
	for row > 0 {
		row--
		l = e.lines[row]
		if strings.TrimSpace(string(l)) != "" || len(l) == 0 {
			return row, wordStartBefore(l, len(l))
		}
	}
	return 0, 0
}

func (e *Editor) wordEnd(row, col int) (int, int) {
	l := e.lines[row]
	if col+1 < len(l) {
		end := wordEndInLine(l, col+1)
		if class(l[end]) != 0 {
			return row, end
		}
	}
	for row < len(e.lines)-1 {
		row++
		l = e.lines[row]
		if strings.TrimSpace(string(l)) != "" {
			return row, wordEndInLine(l, 0)
		}
	}
	return row, col
}

func (e *Editor) matchBracket() {
	pairs := map[rune]rune{'(': ')', '[': ']', '{': '}', ')': '(', ']': '[', '}': '{'}
	line := e.lines[e.row]
	if e.col >= len(line) {
		return
	}
	open := line[e.col]
	close, ok := pairs[open]
	if !ok {
		return
	}
	dir := 1
	if strings.ContainsRune(")]}", open) {
		dir = -1
	}
	depth := 0
	r, c := e.row, e.col
	for {
		l := e.lines[r]
		for c >= 0 && c < len(l) {
			switch l[c] {
			case open:
				depth++
			case close:
				depth--
				if depth == 0 {
					e.row, e.col = r, c
					return
				}
			}
			c += dir
		}
		r += dir
		if r < 0 || r >= len(e.lines) {
			return
		}
		if dir > 0 {
			c = 0
		} else {
			c = len(e.lines[r]) - 1
		}
	}
}
