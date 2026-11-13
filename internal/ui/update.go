package ui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/jhaton/leetbub/internal/editor"
)

// Update handles a message, then transmits any images the next frame needs
// and copies editor yanks to the system clipboard.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.onTerminalEvent(msg) {
		return m, m.syncImages()
	}
	_, cmd := m.handle(msg)
	cmds := []tea.Cmd{cmd, m.syncImages()}
	for _, ed := range []*editor.Editor{m.code, m.tests} {
		if text, ok := ed.TakeClipboard(); ok {
			cmds = append(cmds, copyToClipboard(text))
		}
	}
	return m, tea.Batch(cmds...)
}

func (m *Model) handle(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		return m, nil
	case imageMsg:
		m.onImage(msg)
		return m, nil
	case tea.KeyPressMsg:
		return m, m.onKey(msg)
	case tea.PasteMsg:
		return m, m.onPaste(msg)
	case spinMsg:
		m.spin++
		m.spinning = false
		return m, m.startSpin()
	case toastExpireMsg:
		for i, t := range m.toasts {
			if t.id == msg.id {
				m.toasts = append(m.toasts[:i], m.toasts[i+1:]...)
				break
			}
		}
		return m, nil
	case leaderShowMsg:
		if msg.seq == m.leaderSeq && len(m.leader) > 0 {
			m.leaderShown = true
		}
		return m, nil
	case problemsMsg:
		return m, m.onProblems(msg)
	case questionMsg:
		return m, m.onQuestion(msg)
	case cookiesMsg:
		return m, m.onCookies(msg)
	case userStatusMsg:
		return m, m.onUserStatus(msg)
	case judgeMsg:
		return m, m.onJudge(msg)
	case submissionsMsg:
		return m, m.onSubmissions(msg)
	case submissionCodeMsg:
		return m, m.onSubmissionDetail(msg)
	case aiMsg:
		return m, m.onAI(msg)
	case aiClosedMsg:
		return m, m.onAIClosed(msg)
	case listsMsg:
		return m, m.onLists(msg)
	case voiceMsg:
		return m, m.onVoice(msg)
	case listDetailMsg:
		return m, m.onListDetail(msg)
	case editorDoneMsg:
		return m, m.onEditorDone(msg)
	case configEditedMsg:
		return m, m.onConfigEdited(msg)
	}
	return m, m.forwardToInput(msg)
}

// forwardToInput passes non-key messages (cursor blink etc.) to the active text input.
func (m *Model) forwardToInput(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	switch ov := m.overlay.(type) {
	case *picker:
		ov.input, cmd = ov.input.Update(msg)
		return cmd
	case *prompt:
		ov.input, cmd = ov.input.Update(msg)
		return cmd
	}
	switch m.mode {
	case modeSearch:
		m.search, cmd = m.search.Update(msg)
	case modeChat:
		m.input, cmd = m.input.Update(msg)
	case modeCommand:
		m.cmdline, cmd = m.cmdline.Update(msg)
	}
	return cmd
}

func (m *Model) onPaste(msg tea.PasteMsg) tea.Cmd {
	if p, ok := m.overlay.(paster); ok {
		p.paste(msg.Content)
		return nil
	}
	if m.overlay != nil {
		return nil
	}
	var cmd tea.Cmd
	switch m.mode {
	case modeSearch:
		m.search, cmd = m.search.Update(msg)
		m.refilter()
		return cmd
	case modeChat:
		m.input, cmd = m.input.Update(msg)
		return cmd
	case modeCommand:
		m.cmdline, cmd = m.cmdline.Update(msg)
		return cmd
	}
	if ed := m.currentEditor(); ed != nil && m.q != nil {
		ed.InsertText(msg.Content)
	}
	return nil
}

func (m *Model) onKey(k tea.KeyPressMsg) tea.Cmd {
	if m.overlay != nil {
		ov := m.overlay
		done, cmd := ov.update(m, k)
		if done && m.overlay == ov {
			m.overlay = nil
		}
		return cmd
	}
	switch m.mode {
	case modeCommand:
		return m.keyCommand(k)
	case modeSearch:
		return m.keySearch(k)
	case modeChat:
		return m.keyChat(k)
	}
	if len(m.leader) > 0 {
		return m.handleLeader(k)
	}
	key := k.String()
	if key == "ctrl+s" {
		return m.saveAll(true)
	}

	// Editors in insert/visual mode (or mid-operator, e.g. "r<char>") get every key.
	if ed := m.currentEditor(); ed != nil && m.q != nil && ed.Captures() {
		was := ed.Mode()
		ed.HandleKey(k)
		if was != editor.Normal && ed.Mode() == editor.Normal {
			return m.saveAll(false)
		}
		return nil
	}

	switch key {
	case "space":
		return m.startLeader()
	case ":":
		return m.startCommand()
	case "?":
		return m.showHelp()
	case "q", "ctrl+c":
		return m.quit()
	case "tab":
		m.cycleFocus(1)
		return nil
	case "shift+tab":
		m.cycleFocus(-1)
		return nil
	case "ctrl+h", "ctrl+j", "ctrl+k", "ctrl+l":
		m.moveFocus(key[len(key)-1:])
		return nil
	case "+":
		m.zoom = !m.zoom
		return nil
	}
	if m.currentEditor() == nil && len(key) == 1 && key[0] >= '1' && key[0] <= '6' {
		m.setFocus(pane(key[0] - '1'))
		return nil
	}
	if cmd, handled := m.keyPane(k); handled {
		return cmd
	}
	if key == "esc" && m.zoom {
		m.zoom = false
	}
	return nil
}

func (m *Model) paneHeight(p pane) int {
	r, _ := m.layout()
	return max(1, r[p].h-2)
}

// keyPane handles normal-mode keys for the focused pane.
func (m *Model) keyPane(k tea.KeyPressMsg) (tea.Cmd, bool) {
	key := k.String()
	half := m.paneHeight(m.focus) / 2
	switch m.focus {
	case paneProblems:
		n := len(m.filtered)
		switch key {
		case "j", "down":
			m.probCursor = min(n-1, m.probCursor+1)
		case "k", "up":
			m.probCursor = max(0, m.probCursor-1)
		case "g", "home":
			m.probCursor = 0
		case "G", "end":
			m.probCursor = max(0, n-1)
		case "ctrl+d", "pgdown":
			m.probCursor = min(n-1, m.probCursor+half)
		case "ctrl+u", "pgup":
			m.probCursor = max(0, m.probCursor-half)
		case "enter", "l", "right":
			if p := m.selectedProblem(); p != nil {
				return m.openProblem(p.Slug), true
			}
		case "/":
			return m.startSearch(), true
		case "d":
			m.cycleDifficulty()
		case "s":
			m.cycleStatus()
		case "t":
			return m.pickTag(), true
		case "r":
			return m.randomProblem(""), true
		case "o":
			return m.openBrowser(), true
		case "esc":
			if m.query == "" && m.diffFilter == 0 && m.statFilter == 0 && m.tagFilter == "" && m.list == nil {
				return nil, false
			}
			m.clearFilters()
		default:
			return nil, false
		}
		m.probCursor = max(0, m.probCursor)
		return nil, true

	case paneHistory:
		n := len(m.hist)
		switch key {
		case "j", "down":
			m.histCursor = min(n-1, m.histCursor+1)
		case "k", "up":
			m.histCursor = max(0, m.histCursor-1)
		case "g", "home":
			m.histCursor = 0
		case "G", "end":
			m.histCursor = max(0, n-1)
		case "enter", "l":
			return m.openHistory(), true
		case "R":
			return m.fetchSubmissions(), true
		default:
			return nil, false
		}
		m.histCursor = max(0, m.histCursor)
		return nil, true

	case paneDesc:
		switch key {
		case "j", "down":
			m.descScroll++
		case "k", "up":
			m.descScroll = max(0, m.descScroll-1)
		case "ctrl+d", "pgdown":
			m.descScroll += half
		case "ctrl+u", "pgup":
			m.descScroll = max(0, m.descScroll-half)
		case "g", "home":
			m.descScroll = 0
		case "G", "end":
			m.descScroll = 1 << 30
		case "H":
			return m.revealHint(), true
		case "I":
			return m.openImage(), true
		case "o":
			return m.openBrowser(), true
		default:
			return nil, false
		}
		return nil, true

	case paneChat:
		c := m.chat()
		switch key {
		case "i", "a", "enter":
			return m.startChat(), true
		case "j", "down":
			c.scroll++
		case "k", "up":
			c.follow = false
			c.scroll = max(0, c.scroll-1)
		case "ctrl+d", "pgdown":
			c.scroll += half
		case "ctrl+u", "pgup":
			c.follow = false
			c.scroll = max(0, c.scroll-half)
		case "g", "home":
			c.follow = false
			c.scroll = 0
		case "G", "end":
			c.follow = true
		case "p":
			return m.applyCodeBlock(), true
		case "x":
			return m.clearChat(), true
		case "esc":
			if !c.streaming {
				return nil, false
			}
			return m.stopChat(), true
		default:
			return nil, false
		}
		return nil, true

	case paneEditor:
		if m.q == nil {
			return nil, false
		}
		return nil, m.code.HandleKey(k)

	case paneResult:
		switch key {
		case "[", "]":
			m.resultTab = 1 - m.resultTab
			return nil, true
		}
		if m.resultTab == tabTestcases {
			if m.q == nil {
				return nil, false
			}
			return nil, m.tests.HandleKey(k)
		}
		switch key {
		case "j", "down":
			m.resultScroll++
		case "k", "up":
			m.resultScroll = max(0, m.resultScroll-1)
		case "ctrl+d", "pgdown":
			m.resultScroll += half
		case "ctrl+u", "pgup":
			m.resultScroll = max(0, m.resultScroll-half)
		case "g", "home":
			m.resultScroll = 0
		case "G", "end":
			m.resultScroll = 1 << 30
		default:
			return nil, false
		}
		return nil, true
	}
	return nil, false
}

func (m *Model) keySearch(k tea.KeyPressMsg) tea.Cmd {
	switch k.String() {
	case "esc", "ctrl+c":
		m.mode = modeNormal
		m.search.Blur()
		m.query = ""
		m.refilter()
		return nil
	case "enter":
		m.query = m.search.Value()
		m.mode = modeNormal
		m.search.Blur()
		m.refilter()
		// "/42<enter>" jumps straight to problem 42.
		if isDigits(m.query) && len(m.filtered) > 0 && m.problems[m.filtered[0]].ID == m.query {
			slug := m.problems[m.filtered[0]].Slug
			m.query = ""
			m.refilter()
			m.revealProblem(slug)
			return m.openProblem(slug)
		}
		return nil
	case "up", "ctrl+p", "ctrl+k":
		m.probCursor = max(0, m.probCursor-1)
		return nil
	case "down", "ctrl+n", "ctrl+j":
		m.probCursor = min(len(m.filtered)-1, m.probCursor+1)
		return nil
	}
	before := m.search.Value()
	var cmd tea.Cmd
	m.search, cmd = m.search.Update(k)
	if m.search.Value() != before {
		m.probCursor = 0
		m.refilter()
	}
	return cmd
}

func (m *Model) keyChat(k tea.KeyPressMsg) tea.Cmd {
	switch k.String() {
	case "esc", "ctrl+c":
		m.mode = modeNormal
		m.input.Blur()
		return nil
	case "enter":
		text := m.input.Value()
		m.input.Reset()
		return m.sendChat(text)
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(k)
	return cmd
}
