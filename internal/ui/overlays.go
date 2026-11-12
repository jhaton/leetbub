package ui

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sahilm/fuzzy"
)

// overlay is a modal floating window (picker, prompt, confirm, help).
type overlay interface {
	// update handles a key; done=true closes the overlay.
	update(m *Model, k tea.KeyPressMsg) (done bool, cmd tea.Cmd)
	view(m *Model) string
}

type paster interface{ paste(s string) }

func floatBox(title string, lines []string, w int, color lipgloss.Style) string {
	bc := color.GetForeground()
	body := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).BorderForeground(bc).
		Padding(0, 1).Width(w).
		Render(strings.Join(lines, "\n"))
	out := strings.Split(body, "\n")
	if title != "" && len(out) > 0 {
		t := color.Bold(true).Render(" " + title + " ")
		bw := ansi.StringWidth(out[0])
		tw := ansi.StringWidth(t)
		if tw+4 < bw {
			bs := lipgloss.NewStyle().Foreground(bc)
			out[0] = bs.Render("╭─") + t + bs.Render(strings.Repeat("─", bw-tw-3)+"╮")
		}
	}
	return strings.Join(out, "\n")
}

// ---- picker (snacks/telescope style fuzzy finder) ----

type pickItem struct {
	label string
	hint  string // right-aligned, pre-styled
	value string
}

type picker struct {
	title    string
	items    []pickItem
	input    textinput.Model
	filtered []int
	matches  map[int][]int
	cursor   int
	offset   int
	onSelect func(m *Model, it pickItem) tea.Cmd
}

func newPicker(title string, items []pickItem, initial string, onSelect func(*Model, pickItem) tea.Cmd) *picker {
	p := &picker{title: title, items: items, onSelect: onSelect, input: newInput("❯ ", "type to filter")}
	p.input.SetValue(initial)
	p.input.Focus()
	p.refilter()
	return p
}

func (p *picker) refilter() {
	q := strings.TrimSpace(p.input.Value())
	p.matches = map[int][]int{}
	p.filtered = p.filtered[:0]
	if q == "" {
		for i := range p.items {
			p.filtered = append(p.filtered, i)
		}
	} else {
		labels := make([]string, len(p.items))
		for i, it := range p.items {
			labels[i] = it.label
		}
		for _, r := range fuzzy.Find(q, labels) {
			p.filtered = append(p.filtered, r.Index)
			p.matches[r.Index] = r.MatchedIndexes
		}
	}
	p.cursor, p.offset = 0, 0
}

func (p *picker) paste(s string) {
	p.input.SetValue(p.input.Value() + strings.TrimSpace(s))
	p.input.CursorEnd()
	p.refilter()
}

func (p *picker) update(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	switch k.String() {
	case "esc", "ctrl+c":
		return true, nil
	case "enter":
		if p.cursor < len(p.filtered) {
			it := p.items[p.filtered[p.cursor]]
			return true, p.onSelect(m, it)
		}
		return true, nil
	case "up", "ctrl+p", "ctrl+k":
		p.cursor = max(0, p.cursor-1)
		return false, nil
	case "down", "ctrl+n", "ctrl+j", "tab":
		p.cursor = min(max(0, len(p.filtered)-1), p.cursor+1)
		return false, nil
	case "ctrl+u", "pgup":
		p.cursor = max(0, p.cursor-10)
		return false, nil
	case "ctrl+d", "pgdown":
		p.cursor = min(max(0, len(p.filtered)-1), p.cursor+10)
		return false, nil
	}
	before := p.input.Value()
	var cmd tea.Cmd
	p.input, cmd = p.input.Update(k)
	if p.input.Value() != before {
		p.refilter()
	}
	return false, cmd
}

func (p *picker) view(m *Model) string {
	w := clampInt(m.w*55/100, 40, 90)
	h := clampInt(m.h*55/100, 8, 30)
	iw := w - 4
	p.input.SetWidth(iw - 3)
	lines := []string{p.input.View(), sDim.Render(strings.Repeat("─", iw))}
	listH := h - 4
	if p.cursor < p.offset {
		p.offset = p.cursor
	}
	if p.cursor >= p.offset+listH {
		p.offset = p.cursor - listH + 1
	}
	for i := p.offset; i < min(len(p.filtered), p.offset+listH); i++ {
		idx := p.filtered[i]
		it := p.items[idx]
		sel := i == p.cursor
		base := func(s string) string { return sFg.Render(s) }
		hi := func(s string) string { return sOrange.Bold(true).Render(s) }
		prefix := "  "
		if sel {
			prefix = sMagenta.Render("❯ ")
			base = func(s string) string { return sFg.Bold(true).Background(cSel).Render(s) }
			hi = func(s string) string { return sOrange.Bold(true).Background(cSel).Render(s) }
		}
		hintW := ansi.StringWidth(it.hint)
		label := ansi.Truncate(it.label, max(1, iw-2-hintW-1), "…")
		row := prefix + highlightMatches(label, p.matches[idx], base, hi)
		gap := iw - ansi.StringWidth(row) - hintW
		pad := strings.Repeat(" ", max(1, gap))
		if sel {
			pad = lipgloss.NewStyle().Background(cSel).Render(pad)
		}
		lines = append(lines, row+pad+it.hint)
	}
	for len(lines) < h-2 {
		lines = append(lines, "")
	}
	lines = append(lines, sDim.Render(fmt.Sprintf("%d/%d", len(p.filtered), len(p.items))))
	return floatBox(p.title, lines, w, sMagenta)
}

// ---- prompt ----

type prompt struct {
	title    string
	label    string
	input    textinput.Model
	onSubmit func(m *Model, v string) tea.Cmd
}

func newPrompt(title, label, value string, secret bool, onSubmit func(*Model, string) tea.Cmd) *prompt {
	p := &prompt{title: title, label: label, onSubmit: onSubmit, input: newInput("❯ ", "")}
	if secret {
		p.input.EchoMode = textinput.EchoPassword
		p.input.EchoCharacter = '•'
	}
	p.input.SetValue(value)
	p.input.Focus()
	return p
}

func (p *prompt) paste(s string) {
	p.input.SetValue(p.input.Value() + strings.TrimSpace(s))
	p.input.CursorEnd()
}

func (p *prompt) update(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	switch k.String() {
	case "esc", "ctrl+c":
		return true, nil
	case "enter":
		return true, p.onSubmit(m, strings.TrimSpace(p.input.Value()))
	}
	var cmd tea.Cmd
	p.input, cmd = p.input.Update(k)
	return false, cmd
}

func (p *prompt) view(m *Model) string {
	w := clampInt(m.w/2, 40, 80)
	p.input.SetWidth(w - 8)
	lines := []string{}
	for _, l := range strings.Split(ansi.Wrap(p.label, w-4, " "), "\n") {
		lines = append(lines, sFgDark(l))
	}
	lines = append(lines, "", p.input.View(), "", sDim.Render("enter confirm · esc cancel"))
	return floatBox(p.title, lines, w, sBlue)
}

func sFgDark(s string) string { return lipgloss.NewStyle().Foreground(cFgDark).Render(s) }

// ---- confirm ----

type confirm struct {
	title string
	text  string
	onYes func(m *Model) tea.Cmd
}

func (c *confirm) update(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	switch k.String() {
	case "y", "Y", "enter":
		return true, c.onYes(m)
	case "n", "N", "esc", "q", "ctrl+c":
		return true, nil
	}
	return false, nil
}

func (c *confirm) view(m *Model) string {
	w := clampInt(ansi.StringWidth(c.text)+6, 36, 70)
	lines := strings.Split(ansi.Wrap(sFg.Render(c.text), w-4, " "), "\n")
	lines = append(lines, "", sGreen.Render("y")+sDim.Render("/enter yes  ")+sRed.Render("n")+sDim.Render("/esc no"))
	return floatBox(c.title, lines, w, sYellow)
}

// ---- help ----

type helpView struct{ scroll int }

func (h *helpView) update(m *Model, k tea.KeyPressMsg) (bool, tea.Cmd) {
	switch k.String() {
	case "esc", "q", "?", "ctrl+c", "enter":
		return true, nil
	case "j", "down":
		h.scroll++
	case "k", "up":
		h.scroll = max(0, h.scroll-1)
	case "ctrl+d", "space":
		h.scroll += 10
	case "ctrl+u":
		h.scroll = max(0, h.scroll-10)
	case "g":
		h.scroll = 0
	}
	return false, nil
}

func helpLines() []string {
	sec := func(s string) string { return sMagenta.Bold(true).Render(s) }
	k := func(key, desc string) string { return "  " + sOrange.Render(padRight(key, 14)) + sFg.Render(desc) }
	out := []string{
		sec("Global (normal mode)"),
		k("<space>", "leader menu (which-key)"),
		k(":", "command line (:help for commands)"),
		k("1-6", "focus pane (not in editor panes)"),
		k("tab / S-tab", "next / previous pane"),
		k("ctrl+h/j/k/l", "move focus between panes"),
		k("+", "zoom focused pane"),
		k("ctrl+s", "save code and testcases"),
		k("?", "this help"),
		k("q / ctrl+c", "quit"),
		"",
		sec("[1] Problems"),
		k("j/k g/G", "move · top · bottom"),
		k("ctrl+d/u", "half page"),
		k("enter / l", "open problem"),
		k("/", "filter (number or fuzzy name)"),
		k("d / s", "cycle difficulty / status filter"),
		k("t", "filter by tag"),
		k("<space>fl", "problem lists & study plans"),
		k("<space>fS", "SQL (Database) problems"),
		k("esc", "clear filters and list"),
		k("o", "open in browser"),
		"",
		sec("[2] History"),
		k("enter", "show result and load that code into the editor"),
		"",
		sec("[3] Description"),
		k("j/k ctrl+d/u", "scroll"),
		k("H", "reveal next official hint"),
		k("I", "open the problem's image(s) in the system viewer"),
		"",
		sec("[4] Tutor"),
		k("i / enter", "type a message"),
		k("p", "apply last code block to editor"),
		k("x", "clear conversation"),
		k("esc", "stop streaming"),
		k("j/k G", "scroll · follow"),
		"",
		sec("[5] Editor (vim-style)"),
		k("i a I A o O", "insert"),
		k("esc", "back to normal"),
		k("hjkl w b e", "motions; 0 ^ $ gg G %"),
		k("x dd D dw cw", "delete / change; cc S C s J"),
		k("yy p P", "yank / paste"),
		k(">> <<", "indent / dedent"),
		k("u ctrl+r", "undo / redo"),
		k("v / V", "visual select (char / line)"),
		k("y d c > <", "in visual: copy to clipboard / delete / change / indent"),
		k("o", "in visual: jump to the other end"),
		"",
		sec("[6] Testcases / Result"),
		k("[ ]", "switch tab"),
		k("i", "edit testcases (vim keys)"),
		"",
		sec("Leader (<space>)"),
	}
	var walk func(n *keyNode, prefix string)
	walk = func(n *keyNode, prefix string) {
		for _, c := range n.children {
			key := prefix + displayKey(c.key)
			if c.children != nil {
				walk(c, key)
				continue
			}
			out = append(out, k(key, c.desc))
		}
	}
	walk(leaderTree, "<space>")
	return out
}

func (h *helpView) view(m *Model) string {
	w := clampInt(m.w*60/100, 50, 90)
	hgt := clampInt(m.h-6, 10, 50)
	lines := helpLines()
	h.scroll = clampScroll(h.scroll, len(lines), hgt-2)
	vis := scrollWindow(lines, h.scroll, hgt-2)
	vis = append(append([]string(nil), vis...), "", sDim.Render("j/k scroll · esc close"))
	return floatBox("Keymaps", vis, w, sBlue)
}
