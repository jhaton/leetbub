package ui

import (
	"fmt"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/jhaton/leetbub/internal/editor"
	"github.com/jhaton/leetbub/internal/leetcode"
)

type rect struct{ x, y, w, h int }

const wideMin = 130

// layout computes pane rectangles. In narrow terminals Description, Tutor and
// Editor share the main slot (m.main) like lazygit's main view.
func (m *Model) layout() (r [paneCount]rect, vis [paneCount]bool) {
	bh := m.h - 1
	if m.zoom {
		r[m.focus] = rect{0, 0, m.w, bh}
		vis[m.focus] = true
		return
	}
	split := func(total, pct, minH int) int {
		return clampInt(total*pct/100, minH, total-minH)
	}
	if m.w >= wideMin {
		c1 := clampInt(m.w*22/100, 30, 46)
		rest := m.w - c1
		c2 := rest * 42 / 100
		c3 := rest - c2

		hh := split(bh, 35, 5)
		r[paneProblems] = rect{0, 0, c1, bh - hh}
		r[paneHistory] = rect{0, bh - hh, c1, hh}

		ch := split(bh, 42, 6)
		r[paneDesc] = rect{c1, 0, c2, bh - ch}
		r[paneChat] = rect{c1, bh - ch, c2, ch}

		rh := split(bh, 36, 6)
		r[paneEditor] = rect{c1 + c2, 0, c3, bh - rh}
		r[paneResult] = rect{c1 + c2, bh - rh, c3, rh}
		for i := range vis {
			vis[i] = true
		}
		return
	}
	c1 := clampInt(m.w*30/100, 24, 38)
	rest := m.w - c1
	hh := split(bh, 35, 5)
	r[paneProblems] = rect{0, 0, c1, bh - hh}
	r[paneHistory] = rect{0, bh - hh, c1, hh}
	rh := split(bh, 36, 6)
	for _, p := range []pane{paneDesc, paneChat, paneEditor} {
		r[p] = rect{c1, 0, rest, bh - rh}
	}
	r[paneResult] = rect{c1, bh - rh, rest, rh}
	vis[paneProblems], vis[paneHistory], vis[paneResult], vis[m.main] = true, true, true, true
	return
}

func clampInt(v, lo, hi int) int {
	if hi < lo {
		return lo
	}
	return max(lo, min(v, hi))
}

func (m *Model) View() tea.View {
	v := tea.NewView("")
	v.AltScreen = true
	v.WindowTitle = "leetbub"
	if m.q != nil {
		v.WindowTitle = fmt.Sprintf("leetbub · %s. %s", m.q.FrontendID, m.q.Title)
	}
	if m.w == 0 || m.h == 0 {
		return v
	}
	if m.w < 60 || m.h < 14 {
		v.SetContent(sYellow.Render(fmt.Sprintf("terminal too small (%dx%d), need 60x14", m.w, m.h)))
		return v
	}

	rects, vis := m.layout()
	var layers []*lipgloss.Layer
	for p := range paneCount {
		if !vis[p] {
			continue
		}
		rc := rects[p]
		layers = append(layers, lipgloss.NewLayer(m.renderPane(p, rc.w, rc.h)).X(rc.x).Y(rc.y))
	}
	layers = append(layers, lipgloss.NewLayer(m.statusBar()).X(0).Y(m.h-1))

	z := 1
	if len(m.leader) > 0 && m.leaderShown {
		wk := m.whichKeyView()
		layers = append(layers, lipgloss.NewLayer(wk).X(max(0, m.w-lipgloss.Width(wk)-1)).Y(max(0, m.h-1-lipgloss.Height(wk))).Z(z))
		z++
	}
	if m.overlay != nil {
		ov := m.overlay.view(m)
		layers = append(layers, lipgloss.NewLayer(ov).X(max(0, (m.w-lipgloss.Width(ov))/2)).Y(max(0, (m.h-lipgloss.Height(ov))/3)).Z(z))
		z++
	}
	y := 1
	for _, t := range m.toasts {
		tv := m.toastView(t)
		layers = append(layers, lipgloss.NewLayer(tv).X(max(0, m.w-lipgloss.Width(tv)-2)).Y(y).Z(z))
		y += lipgloss.Height(tv)
	}
	v.SetContent(lipgloss.NewCompositor(layers...).Render())
	return v
}

func (m *Model) renderPane(p pane, w, h int) string {
	focused := m.focus == p
	switch p {
	case paneProblems:
		return m.viewProblems(w, h, focused)
	case paneHistory:
		return m.viewHistory(w, h, focused)
	case paneDesc:
		return m.viewDesc(w, h, focused)
	case paneChat:
		return m.viewChat(w, h, focused)
	case paneEditor:
		return m.viewEditor(w, h, focused)
	case paneResult:
		return m.viewResult(w, h, focused)
	}
	return ""
}

// mainTabs renders the narrow-layout title listing the panes sharing the main slot.
func (m *Model) mainTabs(active pane, focused bool) string {
	if m.w >= wideMin || m.zoom {
		return paneTitle(int(active)+1, paneNames[active], focused)
	}
	var parts []string
	for _, p := range []pane{paneDesc, paneChat, paneEditor} {
		label := fmt.Sprintf("[%d] %s", int(p)+1, paneNames[p])
		switch {
		case p == active && focused:
			parts = append(parts, sGreen.Bold(true).Render(label))
		case p == active:
			parts = append(parts, sFg.Render(label))
		default:
			parts = append(parts, sDim.Render(label))
		}
	}
	return strings.Join(parts, sDim.Render(" │ ")) + " "
}

// ---- problems ----

func (m *Model) viewProblems(w, h int, focused bool) string {
	iw, ih := w-2, h-2
	var body []string
	if m.mode == modeSearch {
		m.search.SetWidth(iw - 3)
		body = append(body, m.search.View())
		ih--
	} else if m.query != "" {
		body = append(body, sOrange.Render("/ ")+sFg.Render(m.query)+sDim.Render("  (esc clears)"))
		ih--
	}

	if len(m.problems) == 0 {
		if m.loadingList {
			body = append(body, sDim.Render(" "+m.spinner()+" loading problems…"))
		} else {
			body = append(body, sDim.Render(" no problems (<space>Lr to refresh)"))
		}
	}
	if m.probCursor < m.probOffset {
		m.probOffset = m.probCursor
	}
	if m.probCursor >= m.probOffset+ih {
		m.probOffset = m.probCursor - ih + 1
	}
	m.probOffset = clampScroll(m.probOffset, len(m.filtered), ih)

	cur := ""
	if m.q != nil {
		cur = m.q.Slug
	}
	idW := 4
	for i := m.probOffset; i < min(len(m.filtered), m.probOffset+ih); i++ {
		pi := m.filtered[i]
		p := m.problems[pi]
		sel := i == m.probCursor
		bg := lipgloss.NewStyle()
		if sel && focused {
			bg = sSelOn
		} else if sel {
			bg = sSelOff
		}
		paint := func(st lipgloss.Style, s string) string {
			if sel {
				st = st.Background(bg.GetBackground()).Bold(focused)
			}
			return st.Render(s)
		}
		icon := paint(sFg, " ")
		switch {
		case p.Status == "ac":
			icon = paint(sGreen, "✓")
		case p.Status == "notac":
			icon = paint(sYellow, "◐")
		case p.PaidOnly:
			icon = paint(sOrange, "$")
		}
		titleSt := sFg
		if p.PaidOnly && !m.premium {
			titleSt = sDim
		}
		if p.Slug == cur {
			titleSt = sCyan
		}
		titleW := iw - idW - 5
		title := ansi.Truncate(p.Title, max(1, titleW), "…")
		titleR := highlightMatches(title, m.matches[pi],
			func(s string) string { return paint(titleSt, s) },
			func(s string) string { return paint(sOrange.Bold(true), s) })
		diff := paint(difficultyStyle(p.Difficulty), strings.ToUpper(p.Difficulty[:min(1, len(p.Difficulty))]))
		left := paint(sFg, " ") + icon + paint(sDim, fmt.Sprintf(" %*s ", idW, p.ID)) + titleR
		gap := iw - ansi.StringWidth(left) - 2
		row := left + paint(sFg, strings.Repeat(" ", max(1, gap))) + diff + paint(sFg, " ")
		body = append(body, fit(row, iw))
	}

	title := paneTitle(1, "Problems", focused)
	var tags []string
	if m.diffFilter > 0 {
		tags = append(tags, difficultyStyle(diffNames[m.diffFilter]).Render(diffNames[m.diffFilter]))
	}
	if m.statFilter > 0 {
		tags = append(tags, sMagenta.Render(statNames[m.statFilter]))
	}
	if m.list != nil {
		tags = append(tags, sBlue.Render("≡ "+m.list.name))
	}
	if m.tagFilter != "" {
		tags = append(tags, sCyan.Render("#"+m.tagFilter))
	}
	if len(tags) > 0 {
		title += strings.Join(tags, sDim.Render("·")) + " "
	}
	footer := ""
	if len(m.filtered) > 0 {
		footer = sDim.Render(fmt.Sprintf(" %d of %d ", m.probCursor+1, len(m.filtered)))
		if p := m.selectedProblem(); p != nil && m.list != nil && m.list.section[p.Slug] != "" {
			footer = sBlue.Render(" "+m.list.section[p.Slug]) + sDim.Render(" ·") + footer
		}
	}
	if m.loadingList && len(m.problems) > 0 {
		footer = sDim.Render(" "+m.spinner()+" syncing ") + footer
	}
	return box(title, footer, body, w, h, focused)
}

// ---- history ----

func histStatus(it histItem) (icon, status, lang, runtime string, ok bool) {
	if it.local != nil {
		e := it.local
		icon = sBlue.Render("▶")
		switch e.Kind {
		case "submit":
			icon = sMagenta.Render("⇡")
		case "draft":
			return sYellow.Render("✎"), "Draft", e.Lang, "", false
		}
		lang = e.Lang
		switch {
		case e.Error != "":
			status = "Error"
		case e.Result != nil:
			status, ok = e.Result.Title(), e.Result.Accepted()
			if e.Result.StatusCode == 10 {
				runtime = e.Result.StatusRuntime
			}
		}
		return
	}
	s := it.remote
	return sCyan.Render("☁"), s.StatusDisplay, s.Lang, s.Runtime, s.StatusDisplay == "Accepted"
}

func (m *Model) viewHistory(w, h int, focused bool) string {
	iw, ih := w-2, h-2
	var body []string
	if m.q == nil {
		body = append(body, sDim.Render(" open a problem to see runs"))
	} else if len(m.hist) == 0 {
		body = append(body, sDim.Render(" no runs yet — <space>r to run"))
	}
	if m.histCursor < m.histOffset {
		m.histOffset = m.histCursor
	}
	if m.histCursor >= m.histOffset+ih {
		m.histOffset = m.histCursor - ih + 1
	}
	m.histOffset = clampScroll(m.histOffset, len(m.hist), ih)
	for i := m.histOffset; i < min(len(m.hist), m.histOffset+ih); i++ {
		it := m.hist[i]
		icon, status, lang, rt, ok := histStatus(it)
		st := sRed
		if it.local != nil && it.local.Kind == "draft" {
			st = sYellow
		}
		if ok {
			st = sGreen
		}
		right := sDim.Render(fmt.Sprintf("%s %4s", rt, ago(it.when)))
		leftW := iw - ansi.StringWidth(right) - 1
		left := ansi.Truncate(" "+icon+" "+st.Render(status)+" "+sDim.Render(lang), max(1, leftW), "…")
		row := left + strings.Repeat(" ", max(1, iw-ansi.StringWidth(left)-ansi.StringWidth(right))) + right
		if i == m.histCursor {
			bg := sSelOff
			if focused {
				bg = sSelOn
			}
			row = bg.Render(ansi.Strip(fit(row, iw)))
		}
		body = append(body, row)
	}
	footer := ""
	if len(m.hist) > 0 {
		footer = sDim.Render(fmt.Sprintf(" %d of %d ", m.histCursor+1, len(m.hist)))
	}
	return box(paneTitle(2, "History", focused), footer, body, w, h, focused)
}

// ---- description ----

var logo = []string{
	"  _           _   _         _    ",
	" | |___ ___ _| |_| |_ _  _| |__ ",
	" | / -_) -_)  _| '_ \\ || | '_ \\",
	" |_\\___\\___|\\__|_.__/\\_,_|_.__/",
}

func (m *Model) welcomeLines() []string {
	var out []string
	for _, l := range logo {
		out = append(out, sMagenta.Render(l))
	}
	out = append(out, "",
		sFg.Render(" Pick a problem on the left and press ")+sOrange.Render("enter")+sFg.Render("."),
		"",
		sOrange.Render(" <space><space>")+sDim.Render("  find problem"),
		sOrange.Render(" <space>fr     ")+sDim.Render("  random problem"),
		sOrange.Render(" /             ")+sDim.Render("  filter list"),
		sOrange.Render(" <space>       ")+sDim.Render("  all commands (which-key)"),
		sOrange.Render(" ?             ")+sDim.Render("  keymaps"),
	)
	return out
}

func (m *Model) descContent(w int) []string {
	if m.q == nil {
		if m.loadingQ != "" {
			return []string{sDim.Render(" " + m.spinner() + " loading " + m.loadingQ + "…")}
		}
		return m.welcomeLines()
	}
	if m.descW == w && m.descVer == m.imgVersion && m.descLines != nil {
		return m.descLines
	}
	q := m.q
	var out []string
	out = append(out, sBold.Render(fmt.Sprintf("%s. %s", q.FrontendID, q.Title)))
	meta := difficultyStyle(q.Difficulty).Render(q.Difficulty)
	if tags := q.TagNames(); len(tags) > 0 {
		meta += sDim.Render(" · " + strings.Join(tags, ", "))
	}
	out = append(out, ansi.Wrap(meta, w, " "), "")
	if q.Content == "" {
		out = append(out, sOrange.Render("Premium problem — description unavailable for this account."))
	} else {
		out = append(out, m.spliceImages(renderMarkdown(m.descView, w), w)...)
	}
	if n := len(q.Hints); n > 0 {
		shown := min(m.state.HintsShown[q.Slug], n)
		out = append(out, "")
		for i := range shown {
			hint := htmlToMarkdown(q.Hints[i])
			out = append(out, sYellow.Render(fmt.Sprintf("Hint %d", i+1)))
			out = append(out, renderMarkdown(hint, w)...)
		}
		if shown < n {
			out = append(out, sDim.Render(fmt.Sprintf("%d hint(s) hidden — press H (or <space>ph) to reveal one", n-shown)))
		}
	}
	m.descW, m.descVer, m.descLines = w, m.imgVersion, out
	return out
}

func (m *Model) viewDesc(w, h int, focused bool) string {
	iw, ih := w-2, h-2
	lines := m.descContent(iw - 1)
	m.descScroll = clampScroll(m.descScroll, len(lines), ih)
	body := make([]string, 0, ih)
	for _, l := range scrollWindow(lines, m.descScroll, ih) {
		body = append(body, " "+l)
	}
	footer := ""
	if len(lines) > ih {
		pct := 100 * (m.descScroll + ih) / len(lines)
		footer = sDim.Render(fmt.Sprintf(" %d%% ", min(100, pct)))
	}
	return box(m.mainTabs(paneDesc, focused), footer, body, w, h, focused)
}

// ---- chat ----

func (m *Model) chatLines(w int) []string {
	c := m.chat()
	if len(c.entries) == 0 {
		return []string{
			sDim.Render("Your tutor can read the problem, your code,"),
			sDim.Render("testcases and results. It nudges rather than"),
			sDim.Render("solving unless you ask for the solution."),
			"",
			sOrange.Render("i") + sDim.Render("            type a message"),
			sOrange.Render("<space>ah") + sDim.Render("    ask for a hint"),
			sOrange.Render("<space>ae") + sDim.Render("    explain my last result"),
			sOrange.Render("<space>ar") + sDim.Render("    review my code"),
			sOrange.Render("<space>ap") + sDim.Render("    apply code block to editor"),
		}
	}
	var out []string
	for i, e := range c.entries {
		last := i == len(c.entries)-1
		if e.cacheW == w && e.cacheLines != nil && !(last && c.streaming) {
			out = append(out, e.cacheLines...)
			continue
		}
		var lines []string
		switch e.role {
		case "user":
			lines = append(lines, sBlue.Bold(true).Render("› you"))
			lines = append(lines, strings.Split(ansi.Wrap(sFg.Render(e.text), w-2, " "), "\n")...)
		case "assistant":
			lines = append(lines, sMagenta.Bold(true).Render("◆ tutor"))
			if strings.TrimSpace(e.text) == "" && last && c.streaming {
				lines = append(lines, sDim.Render(m.spinner()+" thinking…"))
			} else {
				lines = append(lines, renderMarkdown(e.text, w)...)
			}
		case "voice":
			lines = append(lines, sMagenta.Render("◉ voice tutor"))
			lines = append(lines, strings.Split(ansi.Wrap(sFg.Render(e.text), w-2, " "), "\n")...)
		case "tool":
			lines = append(lines, sDim.Render("  ⚙ "+e.text))
		case "error":
			lines = append(lines, strings.Split(ansi.Wrap(sRed.Render("✗ "+e.text), w, " "), "\n")...)
		}
		if e.role != "tool" || (i+1 < len(c.entries) && c.entries[i+1].role != "tool") {
			lines = append(lines, "")
		}
		if !(last && c.streaming) {
			e.cacheW, e.cacheLines = w, lines
		}
		out = append(out, lines...)
	}
	if c.streaming {
		if l := c.entries[len(c.entries)-1]; l.role == "tool" {
			out = append(out, sDim.Render(m.spinner()+" thinking…"))
		}
	}
	return out
}

func (m *Model) viewChat(w, h int, focused bool) string {
	iw, ih := w-2, h-2
	c := m.chat()
	contentH := max(1, ih-2)
	lines := m.chatLines(iw - 1)
	if c.follow {
		c.scroll = max(0, len(lines)-contentH)
	}
	c.scroll = clampScroll(c.scroll, len(lines), contentH)
	body := make([]string, 0, ih)
	for _, l := range scrollWindow(lines, c.scroll, contentH) {
		body = append(body, " "+l)
	}
	for len(body) < contentH {
		body = append(body, "")
	}
	body = append(body, sDim.Render(strings.Repeat("─", iw)))
	if m.mode == modeChat && focused {
		m.input.SetWidth(iw - 4)
		body = append(body, m.input.View())
	} else {
		body = append(body, sDim.Render("› i to ask · <space>a ai menu"))
	}
	title := m.mainTabs(paneChat, focused)
	switch m.voiceState {
	case "loading":
		title += sDim.Render(m.spinner()+" voice") + " "
	case "live":
		title += sRed.Render("◉ voice") + " "
	}
	if c.streaming {
		title += sMagenta.Render(m.spinner()) + " "
	}
	footer := sDim.Render(" " + m.agent.Model + " ")
	if !c.follow && len(lines) > contentH {
		footer = sYellow.Render(" ↓ G to follow ") + footer
	}
	return box(title, footer, body, w, h, focused)
}

// ---- editor ----

func (m *Model) viewEditor(w, h int, focused bool) string {
	iw, ih := w-2, h-2
	title := m.mainTabs(paneEditor, focused)
	if m.q == nil {
		return box(title, "", []string{sDim.Render(" no problem open")}, w, h, focused)
	}
	title += sOrange.Render(m.lang) + " " + sDim.Render(filepath.Base(m.st.SolutionPath(m.q.FrontendID, m.q.Slug, m.lang)))
	if m.code.Version() != m.codeSaved {
		title += sYellow.Render(" [+]")
	}
	title += " "
	ln, col := m.code.Cursor()
	footer := sDim.Render(fmt.Sprintf(" %d:%d ", ln, col))
	if p := m.code.Pending(); p != "" {
		footer = sOrange.Render(" "+p+" ") + footer
	}
	body := strings.Split(m.code.View(iw, ih, focused && m.overlay == nil), "\n")
	return box(title, footer, body, w, h, focused)
}

// ---- testcases / result ----

func (m *Model) viewResult(w, h int, focused bool) string {
	iw, ih := w-2, h-2
	tab := func(name string, active bool) string {
		switch {
		case active && focused:
			return sGreen.Bold(true).Render(name)
		case active:
			return sFg.Bold(true).Render(name)
		}
		return sDim.Render(name)
	}
	num := sDim.Render("[6] ")
	if focused {
		num = sGreen.Bold(true).Render("[6] ")
	}
	title := num + tab("Testcases", m.resultTab == tabTestcases) + sDim.Render(" │ ") + tab("Result", m.resultTab == tabResult) + " "
	footer := sDim.Render(" [ ] switch tab ")

	var body []string
	if m.resultTab == tabTestcases {
		if m.q == nil {
			body = []string{sDim.Render(" no problem open")}
		} else {
			body = strings.Split(m.tests.View(iw, ih, focused && m.overlay == nil), "\n")
			if m.tests.Mode() != editor.Insert {
				footer = sDim.Render(" i edit · <space>tr reset ") + footer
			}
		}
		return box(title, footer, body, w, h, focused)
	}

	if m.running != "" {
		label := map[string]string{"run": "Running", "submit": "Judging submission"}[m.running]
		body = append(body, sYellow.Render(" "+m.spinner()+" "+label+"…"), "")
	}
	var params []string
	if m.q != nil {
		params = m.q.ParamNames()
	}
	lines := resultLines(m.shown, params, iw-2)
	m.resultScroll = clampScroll(m.resultScroll, len(lines), ih-len(body))
	for _, l := range scrollWindow(lines, m.resultScroll, ih-len(body)) {
		body = append(body, " "+l)
	}
	return box(title, footer, body, w, h, focused)
}

// ---- status bar ----

func (m *Model) currentEditor() *editor.Editor {
	switch {
	case m.focus == paneEditor:
		return m.code
	case m.focus == paneResult && m.resultTab == tabTestcases:
		return m.tests
	}
	return nil
}

func (m *Model) statusBar() string {
	if m.mode == modeCommand {
		m.cmdline.SetWidth(m.w - 2)
		return fit(m.cmdline.View(), m.w)
	}
	label, color := "NORMAL", cBlue
	switch {
	case m.mode == modeSearch:
		label, color = "SEARCH", cMagenta
	case m.mode == modeChat:
		label, color = "INSERT", cGreen
	case len(m.leader) > 0:
		label, color = "LEADER", cMagenta
	case m.currentEditor() != nil && m.currentEditor().Mode() == editor.Insert:
		label, color = "INSERT", cGreen
	case m.currentEditor() != nil && m.currentEditor().Mode() == editor.Visual:
		label, color = "VISUAL", cMagenta
	case m.currentEditor() != nil && m.currentEditor().Mode() == editor.VisualLine:
		label, color = "V-LINE", cMagenta
	}
	pill := lipgloss.NewStyle().Background(color).Foreground(cBgDark).Bold(true).Padding(0, 1).Render(label)
	seg := lipgloss.NewStyle().Background(cBgHi).Foreground(cFg).Padding(0, 1)
	left := pill + seg.Render(paneNames[m.focus])
	if m.q != nil {
		left += lipgloss.NewStyle().Foreground(cFgDark).Padding(0, 1).Render(fmt.Sprintf("%s. %s", m.q.FrontendID, m.q.Title))
	}
	if m.running != "" {
		left += sYellow.Render(" " + m.spinner() + " " + m.running + "ning")
	}

	user := sRed.Render("not signed in")
	if m.signedIn {
		user = sGreen.Render("● " + m.username)
	}
	right := sOrange.Render(m.lang) + sDim.Render(" │ ") + user + " "
	if m.voiceState == "live" {
		right = sRed.Render("◉ voice") + sDim.Render(" │ ") + right
	}

	hints := m.hints()
	space := m.w - ansi.StringWidth(left) - ansi.StringWidth(right)
	mid := ""
	if hw := ansi.StringWidth(hints); hw+4 <= space {
		pad := (space - hw) / 2
		mid = strings.Repeat(" ", pad) + hints
	}
	gap := max(0, m.w-ansi.StringWidth(left)-ansi.StringWidth(mid)-ansi.StringWidth(right))
	return fit(left+mid+strings.Repeat(" ", gap)+right, m.w)
}

func (m *Model) hints() string {
	k := func(key, desc string) string { return sBlue.Render(key) + sDim.Render(" "+desc) }
	sep := sDim.Render("  ")
	switch {
	case m.mode == modeSearch:
		return k("enter", "keep") + sep + k("esc", "clear") + sep + k("↑↓", "move")
	case m.mode == modeChat:
		return k("enter", "send") + sep + k("esc", "normal")
	case m.currentEditor() != nil && m.currentEditor().Mode() == editor.Insert:
		return k("esc", "normal") + sep + k("ctrl+s", "save")
	case m.currentEditor() != nil && m.currentEditor().Mode() != editor.Normal:
		return k("y", "copy") + sep + k("d", "delete") + sep + k("c", "change") + sep + k(">/<", "indent") + sep + k("esc", "cancel")
	}
	switch m.focus {
	case paneProblems:
		return k("enter", "open") + sep + k("/", "filter") + sep + k("d", "difficulty") + sep + k("s", "status") + sep + k("<space>", "menu")
	case paneHistory:
		return k("enter", "load code + result") + sep + k("R", "refresh") + sep + k("<space>", "menu")
	case paneDesc:
		return k("j/k", "scroll") + sep + k("H", "hint") + sep + k("o", "browser") + sep + k("<space>", "menu")
	case paneChat:
		return k("i", "ask") + sep + k("p", "apply code") + sep + k("x", "clear") + sep + k("<space>", "menu")
	case paneEditor:
		return k("i", "insert") + sep + k("<space>r", "run") + sep + k("<space>s", "submit") + sep + k("<space>e", "$EDITOR")
	case paneResult:
		return k("[ ]", "tab") + sep + k("i", "edit") + sep + k("<space>r", "run")
	}
	return ""
}

func (m *Model) toastView(t toast) string {
	c, icon := cBlue, "ℹ"
	switch t.level {
	case "ok":
		c, icon = cGreen, "✓"
	case "warn":
		c, icon = cYellow, "!"
	case "error":
		c, icon = cRed, "✗"
	}
	// Width includes border (2) and padding (2); the icon takes 2 more cells.
	textW := clampInt(ansi.StringWidth(t.text), 14, max(14, m.w/3))
	text := ansi.Wrap(t.text, textW, " ")
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).BorderForeground(c).
		Foreground(cFg).Padding(0, 1).Width(textW + 6).
		Render(lipgloss.NewStyle().Foreground(c).Render(icon) + " " + text)
}

func problemLabel(p leetcode.Problem) string { return p.ID + ". " + p.Title }
