package ui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/jhaton/leetbub/internal/store"
)

type command struct {
	name, args, desc string
	run              func(m *Model, arg string) tea.Cmd
}

var commands []command

func init() {
	commands = []command{
		{"open", "<number|slug>", "open a problem", func(m *Model, a string) tea.Cmd {
			if a == "" {
				return m.pickProblem()
			}
			return m.openProblem(a)
		}},
		{"lang", "[slug]", "set language (picker without argument)", func(m *Model, a string) tea.Cmd {
			if a == "" {
				return m.pickLanguage()
			}
			return m.setLanguage(a)
		}},
		{"run", "", "run against testcases", func(m *Model, _ string) tea.Cmd { return m.runCode() }},
		{"submit", "", "submit solution", func(m *Model, _ string) tea.Cmd { return m.confirmSubmit() }},
		{"w", "", "save", func(m *Model, _ string) tea.Cmd { return m.saveAll(true) }},
		{"q", "", "quit", func(m *Model, _ string) tea.Cmd { return m.quit() }},
		{"wq", "", "save and quit", func(m *Model, _ string) tea.Cmd { return m.quit() }},
		{"random", "[easy|medium|hard]", "open a random problem", func(m *Model, a string) tea.Cmd { return m.randomProblem(a) }},
		{"filter", "[easy|medium|hard|todo|solved|attempted|sql|all]", "filter the problem list", (*Model).cmdFilter},
		{"tag", "", "filter by tag", func(m *Model, _ string) tea.Cmd { return m.pickTag() }},
		{"list", "[name|clear]", "show a problem list or study plan", func(m *Model, a string) tea.Cmd {
			switch a {
			case "clear", "all", "none":
				m.list = nil
				m.refilter()
				return nil
			}
			return m.openListPicker(a)
		}},
		{"ask", "<message>", "ask the AI tutor", func(m *Model, a string) tea.Cmd {
			if a == "" {
				return m.startChat()
			}
			return m.sendChat(a)
		}},
		{"hint", "", "reveal the next official hint", func(m *Model, _ string) tea.Cmd { return m.revealHint() }},
		{"model", "[id]", "show or set the OpenRouter model", func(m *Model, a string) tea.Cmd {
			if a == "" {
				return m.notify("info", "model: "+m.agent.Model)
			}
			m.agent.Model = a
			return m.notify("ok", "model: "+a)
		}},
		{"apply", "", "apply the tutor's last code block", func(m *Model, _ string) tea.Cmd { return m.applyCodeBlock() }},
		{"clear", "", "clear the tutor chat", func(m *Model, _ string) tea.Cmd { return m.clearChat() }},
		{"voice", "[stop|pick|random|NATF2…]", "voice tutor: toggle, stop, audition voices, or start with a voice", func(m *Model, a string) tea.Cmd {
			switch a {
			case "":
				return m.toggleVoice()
			case "stop":
				m.stopVoice()
				return nil
			case "pick":
				return m.pickVoice()
			}
			return m.startVoice(a)
		}},
		{"reset", "", "reset code to the template", func(m *Model, _ string) tea.Cmd { return m.confirmReset() }},
		{"edit", "", "open code in $EDITOR", func(m *Model, _ string) tea.Cmd { return m.openExternal() }},
		{"import", "[auto|brave-origin|brave|chrome]", "import LeetCode cookies from a browser", func(m *Model, a string) tea.Cmd {
			if a == "" {
				return m.pickBrowser()
			}
			return tea.Batch(m.notify("info", "importing cookies from "+a+"…"), m.importCookies(a, true))
		}},
		{"login", "", "paste LeetCode cookies", func(m *Model, _ string) tea.Cmd { return m.promptCookies() }},
		{"logout", "", "forget stored cookies", func(m *Model, _ string) tea.Cmd { return m.signOut() }},
		{"refresh", "", "refetch the problem list", func(m *Model, _ string) tea.Cmd {
			m.loadingList = true
			return tea.Batch(m.fetchProblems(), m.startSpin())
		}},
		{"config", "", "edit config.toml", func(m *Model, _ string) tea.Cmd { return m.editConfig() }},
		{"zoom", "", "toggle zoom", func(m *Model, _ string) tea.Cmd { m.zoom = !m.zoom; return nil }},
		{"help", "", "keymaps", func(m *Model, _ string) tea.Cmd { return m.showHelp() }},
	}
}

func (m *Model) startCommand() tea.Cmd {
	m.mode = modeCommand
	m.cmdline.Reset()
	var sugg []string
	for _, c := range commands {
		sugg = append(sugg, c.name)
	}
	langs := store.Languages()
	if m.q != nil {
		langs = langs[:0:0]
		for _, s := range m.q.CodeSnippets {
			langs = append(langs, s.LangSlug)
		}
	}
	for _, l := range langs {
		sugg = append(sugg, "lang "+l)
	}
	for _, f := range []string{"easy", "medium", "hard", "todo", "solved", "attempted", "sql", "all"} {
		sugg = append(sugg, "filter "+f)
	}
	for _, b := range []string{"auto", "brave-origin", "brave", "chrome"} {
		sugg = append(sugg, "import "+b)
	}
	m.cmdline.SetSuggestions(sugg)
	m.cmdline.ShowSuggestions = true
	return m.cmdline.Focus()
}

func (m *Model) keyCommand(k tea.KeyPressMsg) tea.Cmd {
	switch k.String() {
	case "esc", "ctrl+c":
		m.mode = modeNormal
		m.cmdline.Blur()
		return nil
	case "enter":
		line := strings.TrimSpace(m.cmdline.Value())
		m.mode = modeNormal
		m.cmdline.Blur()
		return m.execCommand(line)
	}
	var cmd tea.Cmd
	m.cmdline, cmd = m.cmdline.Update(k)
	return cmd
}

func (m *Model) execCommand(line string) tea.Cmd {
	if line == "" {
		return nil
	}
	if isDigits(line) { // ":42" opens problem 42
		return m.openProblem(line)
	}
	name, arg, _ := strings.Cut(line, " ")
	arg = strings.TrimSpace(arg)
	switch name {
	case "quit", "qa", "qa!", "q!", "x", "xa", "wqa":
		name = "q"
	}
	for _, c := range commands {
		if c.name == name {
			return c.run(m, arg)
		}
	}
	// Unique prefix match (":sub" → submit).
	var hit *command
	for i, c := range commands {
		if strings.HasPrefix(c.name, name) {
			if hit != nil {
				hit = nil
				break
			}
			hit = &commands[i]
		}
	}
	if hit != nil {
		return hit.run(m, arg)
	}
	return m.notify("error", fmt.Sprintf("not a command: %s (try :help)", name))
}

func (m *Model) cmdFilter(arg string) tea.Cmd {
	switch strings.ToLower(arg) {
	case "", "all":
		m.clearFilters()
	case "easy":
		m.diffFilter = 1
	case "medium":
		m.diffFilter = 2
	case "hard":
		m.diffFilter = 3
	case "todo":
		m.statFilter = 1
	case "solved":
		m.statFilter = 2
	case "attempted":
		m.statFilter = 3
	case "sql", "database":
		m.tagFilter = "Database"
	default:
		return m.notify("error", "unknown filter "+arg)
	}
	m.refilter()
	m.setFocus(paneProblems)
	return nil
}
