package ui

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// keyNode is a which-key entry: either a group (children) or an action.
type keyNode struct {
	key      string
	desc     string
	children []*keyNode
	action   func(m *Model) tea.Cmd
}

func group(key, desc string, children ...*keyNode) *keyNode {
	return &keyNode{key: key, desc: desc, children: children}
}

func act(key, desc string, fn func(m *Model) tea.Cmd) *keyNode {
	return &keyNode{key: key, desc: desc, action: fn}
}

func focusPane(p pane) func(m *Model) tea.Cmd {
	return func(m *Model) tea.Cmd { m.setFocus(p); return nil }
}

func moveFocus(dir string) func(m *Model) tea.Cmd {
	return func(m *Model) tea.Cmd { m.moveFocus(dir); return nil }
}

// leaderTree mirrors LazyVim's <leader> layout where it makes sense. It is
// built in init because actions (e.g. the help overlay) read it back.
var leaderTree *keyNode

func init() { leaderTree = buildLeaderTree() }

func buildLeaderTree() *keyNode {
	return group("space", "leader",
		act("space", "Find problem", (*Model).pickProblem),
		act("/", "Filter problem list", (*Model).startSearch),
		act("r", "Run code", (*Model).runCode),
		act("s", "Submit code", (*Model).confirmSubmit),
		act("e", "Open in $EDITOR", (*Model).openExternal),
		act("o", "Open in browser", (*Model).openBrowser),
		act("?", "Keymaps", (*Model).showHelp),
		group("v", "voice tutor",
			act("v", "Voice tutor on/off", (*Model).toggleVoice),
			act("p", "Pick / audition a voice", (*Model).pickVoice),
		),
		group("f", "find",
			act("f", "Find problem", (*Model).pickProblem),
			act("r", "Random problem", func(m *Model) tea.Cmd { return m.randomProblem("") }),
			act("d", "Cycle difficulty filter", func(m *Model) tea.Cmd { m.cycleDifficulty(); return nil }),
			act("s", "Cycle status filter", func(m *Model) tea.Cmd { m.cycleStatus(); return nil }),
			act("t", "Filter by tag", (*Model).pickTag),
			act("l", "Problem lists & study plans", func(m *Model) tea.Cmd { return m.openListPicker("") }),
			act("S", "SQL (Database) problems", func(m *Model) tea.Cmd { return m.cmdFilter("sql") }),
			act("c", "Clear filters", func(m *Model) tea.Cmd { m.clearFilters(); return nil }),
		),
		group("c", "code",
			act("l", "Language", (*Model).pickLanguage),
			act("r", "Reset to template", (*Model).confirmReset),
			act("e", "Open in $EDITOR", (*Model).openExternal),
			act("y", "Yank to clipboard", (*Model).yankCode),
			act("p", "Apply AI code block", (*Model).applyCodeBlock),
			act("w", "Write (save)", func(m *Model) tea.Cmd { return m.saveAll(true) }),
		),
		group("t", "testcases",
			act("e", "Edit testcases", func(m *Model) tea.Cmd {
				m.resultTab = tabTestcases
				m.setFocus(paneResult)
				m.tests.EnterInsert()
				return nil
			}),
			act("r", "Reset to examples", (*Model).resetTestcases),
			act("a", "Add last failing case", (*Model).addFailingCase),
		),
		group("a", "ai tutor",
			act("a", "Ask", func(m *Model) tea.Cmd { return m.startChat() }),
			act("h", "Hint for next step", func(m *Model) tea.Cmd { return m.sendChat(promptHint) }),
			act("e", "Explain last result", func(m *Model) tea.Cmd { return m.sendChat(promptExplain) }),
			act("r", "Review my code", func(m *Model) tea.Cmd { return m.sendChat(promptReview) }),
			act("c", "Complexity analysis", func(m *Model) tea.Cmd { return m.sendChat(promptComplexity) }),
			act("S", "Show full solution", func(m *Model) tea.Cmd { return m.sendChat(promptSolution) }),
			act("p", "Apply code block", (*Model).applyCodeBlock),
			act("x", "Clear chat", (*Model).clearChat),
			act("s", "Stop response", (*Model).stopChat),
			act("m", "Set model", (*Model).promptModel),
		),
		group("p", "problem",
			act("h", "Reveal hint", (*Model).revealHint),
			act("i", "Open image", (*Model).openImage),
			act("o", "Open in browser", (*Model).openBrowser),
			act("R", "Reload problem", (*Model).reloadProblem),
			act("s", "Fetch submissions", (*Model).fetchSubmissions),
		),
		group("L", "leetcode",
			act("i", "Import browser cookies", (*Model).pickBrowser),
			act("p", "Paste cookies", (*Model).promptCookies),
			act("r", "Refresh problem list", func(m *Model) tea.Cmd { m.loadingList = true; return tea.Batch(m.fetchProblems(), m.startSpin()) }),
			act("s", "Account status", func(m *Model) tea.Cmd { return m.checkUser() }),
			act("x", "Sign out (forget cookies)", (*Model).signOut),
		),
		group("u", "ui",
			act("z", "Zoom pane", func(m *Model) tea.Cmd { m.zoom = !m.zoom; return nil }),
			act("r", "Toggle relative numbers", func(m *Model) tea.Cmd { m.code.RelNumbers = !m.code.RelNumbers; return nil }),
			act("i", "Toggle image recolor", (*Model).toggleInvertImages),
			act("p", "Toggle auto pairs", func(m *Model) tea.Cmd {
				m.setAutoPairs(!m.code.AutoPairs)
				state := "off"
				if m.code.AutoPairs {
					state = "on"
				}
				return m.notify("info", "auto pairs "+state)
			}),
			act("C", "Edit config", (*Model).editConfig),
		),
		group("w", "windows",
			act("h", "Focus left", moveFocus("h")),
			act("j", "Focus down", moveFocus("j")),
			act("k", "Focus up", moveFocus("k")),
			act("l", "Focus right", moveFocus("l")),
			act("w", "Next pane", func(m *Model) tea.Cmd { m.cycleFocus(1); return nil }),
			act("m", "Maximize", func(m *Model) tea.Cmd { m.zoom = !m.zoom; return nil }),
			act("1", "Problems", focusPane(paneProblems)),
			act("2", "History", focusPane(paneHistory)),
			act("3", "Description", focusPane(paneDesc)),
			act("4", "Tutor", focusPane(paneChat)),
			act("5", "Editor", focusPane(paneEditor)),
			act("6", "Testcases/Result", focusPane(paneResult)),
		),
		group("q", "quit",
			act("q", "Quit", (*Model).quit),
		),
	)
}

func (m *Model) leaderNode() *keyNode {
	n := leaderTree
	for _, k := range m.leader[1:] {
		for _, c := range n.children {
			if c.key == k {
				n = c
				break
			}
		}
	}
	return n
}

func (m *Model) startLeader() tea.Cmd {
	m.leader = []string{"space"}
	return m.scheduleLeaderPopup()
}

func (m *Model) scheduleLeaderPopup() tea.Cmd {
	m.leaderShown = false
	m.leaderSeq++
	seq := m.leaderSeq
	return tea.Tick(200*time.Millisecond, func(time.Time) tea.Msg { return leaderShowMsg{seq} })
}

func (m *Model) handleLeader(k tea.KeyPressMsg) tea.Cmd {
	key := k.String()
	switch key {
	case "esc", "ctrl+c":
		m.leader = nil
		return nil
	case "backspace":
		if len(m.leader) > 1 {
			m.leader = m.leader[:len(m.leader)-1]
			return nil
		}
		m.leader = nil
		return nil
	}
	node := m.leaderNode()
	for _, c := range node.children {
		if c.key != key {
			continue
		}
		if c.action != nil {
			m.leader = nil
			return c.action(m)
		}
		m.leader = append(m.leader, key)
		if m.leaderShown {
			return nil
		}
		return m.scheduleLeaderPopup()
	}
	// Unknown key: close the menu like which-key does.
	m.leader = nil
	return nil
}

func displayKey(k string) string {
	if k == "space" {
		return "<space>"
	}
	return k
}

func (m *Model) whichKeyView() string {
	node := m.leaderNode()
	path := make([]string, len(m.leader))
	for i, k := range m.leader {
		path[i] = displayKey(k)
	}
	keyW := 1
	for _, c := range node.children {
		keyW = max(keyW, ansi.StringWidth(displayKey(c.key)))
	}
	var rows []string
	for _, c := range node.children {
		key := sOrange.Render(padRight(displayKey(c.key), keyW))
		arrow := sDim.Render(" ➜ ")
		desc := sFg.Render(c.desc)
		if c.children != nil {
			desc = sBlue.Render("+" + c.desc)
		}
		rows = append(rows, key+arrow+desc)
	}
	rows = append(rows, "", sDim.Render("esc close · ⌫ back"))
	content := strings.Join(rows, "\n")
	title := sMagenta.Bold(true).Render(" " + strings.Join(path, "") + " ")
	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).BorderForeground(cMagenta).
		Padding(0, 1).Render(content)
	// Splice the title into the top border.
	lines := strings.Split(box, "\n")
	if len(lines) > 0 {
		bw := ansi.StringWidth(lines[0])
		tw := ansi.StringWidth(title)
		if tw+4 < bw {
			bs := lipgloss.NewStyle().Foreground(cMagenta)
			lines[0] = bs.Render("╭─") + title + bs.Render(strings.Repeat("─", bw-tw-3)+"╮")
		}
	}
	return strings.Join(lines, "\n")
}

func padRight(s string, w int) string {
	if d := w - ansi.StringWidth(s); d > 0 {
		return s + strings.Repeat(" ", d)
	}
	return s
}
