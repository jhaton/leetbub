package editor

import tea "charm.land/bubbletea/v2"

// motion moves the cursor for a motion key, shared by normal and visual mode.
// vertical motions keep wantCol so j/k preserve the column.
func (e *Editor) motion(s string) (ok, vertical bool) {
	line := e.lines[e.row]
	switch s {
	case "h", "left", "backspace":
		e.col = max(0, e.col-e.takeCount())
	case "l", "right":
		e.col = min(e.maxCol(), e.col+e.takeCount())
	case "j", "down":
		e.moveVert(e.takeCount())
		return true, true
	case "k", "up":
		e.moveVert(-e.takeCount())
		return true, true
	case "ctrl+d":
		e.count = 0
		e.moveVert(max(1, e.lastH/2))
		e.top = clamp(e.top+max(1, e.lastH/2), 0, max(0, len(e.lines)-1))
		return true, true
	case "ctrl+u":
		e.count = 0
		e.moveVert(-max(1, e.lastH/2))
		e.top = max(0, e.top-max(1, e.lastH/2))
		return true, true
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
	default:
		return false, false
	}
	return true, false
}

func (e *Editor) indentLines(from, to int, right bool) {
	for i := from; i <= to; i++ {
		if right {
			if len(e.lines[i]) > 0 {
				e.lines[i] = append([]rune(e.Indent), e.lines[i]...)
			}
		} else {
			ws := leadingWS(e.lines[i])
			e.lines[i] = e.lines[i][min(len(ws), len([]rune(e.Indent))):]
		}
	}
}

// selection returns the ordered selection: rows [sr, er] and, for charwise
// mode, columns from sc on the first row to ec (exclusive) on the last row.
func (e *Editor) selection() (sr, sc, er, ec int) {
	sr, sc, er, ec = e.arow, e.acol, e.row, e.col
	if sr > er || (sr == er && sc > ec) {
		sr, sc, er, ec = er, ec, sr, sc
	}
	if e.mode == VisualLine {
		return sr, 0, er, len(e.lines[er])
	}
	return sr, sc, er, min(ec+1, len(e.lines[er]))
}

func (e *Editor) selectedText() (lines []string, linewise bool) {
	sr, sc, er, ec := e.selection()
	if e.mode == VisualLine {
		for _, l := range e.lines[sr : er+1] {
			lines = append(lines, string(l))
		}
		return lines, true
	}
	if sr == er {
		return []string{string(e.lines[sr][min(sc, ec):ec])}, false
	}
	lines = append(lines, string(e.lines[sr][min(sc, len(e.lines[sr])):]))
	for _, l := range e.lines[sr+1 : er] {
		lines = append(lines, string(l))
	}
	return append(lines, string(e.lines[er][:ec])), false
}

func (e *Editor) exitVisual() {
	e.mode = Normal
	e.pending, e.count = "", 0
	e.clampCursor()
	e.wantCol = e.col
}

// deleteSelection removes the selection into the register; change=true then
// enters insert mode in its place.
func (e *Editor) deleteSelection(change bool) {
	sr, sc, er, ec := e.selection()
	linewise := e.mode == VisualLine
	e.pushUndo()
	e.setReg(e.selectedText())
	if linewise {
		indent := append([]rune(nil), leadingWS(e.lines[sr])...)
		e.lines = append(e.lines[:sr], e.lines[er+1:]...)
		if change {
			e.lines = append(e.lines[:sr], append([][]rune{indent}, e.lines[sr:]...)...)
		}
		if len(e.lines) == 0 {
			e.lines = [][]rune{{}}
		}
		e.row = min(sr, len(e.lines)-1)
		e.col = len(leadingWS(e.lines[e.row]))
	} else {
		first, last := e.lines[sr], e.lines[er]
		joined := append(append([]rune(nil), first[:min(sc, len(first))]...), last[ec:]...)
		e.lines = append(e.lines[:sr], append([][]rune{joined}, e.lines[er+1:]...)...)
		e.row, e.col = sr, min(sc, len(joined))
	}
	e.changed()
	if change {
		e.mode = Insert
		e.inInsert = true
		return
	}
	e.exitVisual()
}

func (e *Editor) handleVisual(k tea.KeyPressMsg) {
	s := k.String()
	if e.pending == "g" {
		e.handlePending(s, k.Text)
		return
	}
	if len(s) == 1 && s[0] >= '0' && s[0] <= '9' && (s != "0" || e.count > 0) {
		e.count = e.count*10 + int(s[0]-'0')
		return
	}
	if ok, vertical := e.motion(s); ok {
		e.count = 0
		e.clampCursor()
		if !vertical {
			e.wantCol = e.col
		}
		return
	}
	e.count = 0
	switch s {
	case "esc", "ctrl+c", "ctrl+[":
		e.exitVisual()
	case "v", "V":
		target := Visual
		if s == "V" {
			target = VisualLine
		}
		if e.mode == target {
			e.exitVisual()
		} else {
			e.mode = target
		}
	case "o":
		e.arow, e.acol, e.row, e.col = e.row, e.col, e.arow, e.acol
	case "g":
		e.pending = "g"
	case "y", "Y":
		sr, sc, _, _ := e.selection()
		e.setReg(e.selectedText())
		e.row, e.col = sr, sc
		e.exitVisual()
	case "d", "x", "delete", "D", "X":
		e.deleteSelection(false)
	case "c", "s", "C", "S":
		e.deleteSelection(true)
	case ">", "<":
		sr, _, er, _ := e.selection()
		e.pushUndo()
		e.indentLines(sr, er, s == ">")
		e.row, e.col = sr, len(leadingWS(e.lines[sr]))
		e.changed()
		e.exitVisual()
	}
}
