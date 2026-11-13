package ui

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"os/exec"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/jhaton/leetbub/internal/ai"
	"github.com/jhaton/leetbub/internal/auth"
	"github.com/jhaton/leetbub/internal/config"
	"github.com/jhaton/leetbub/internal/leetcode"
	"github.com/jhaton/leetbub/internal/store"
)

const (
	promptHint       = "Give me a hint for the next step. Keep it short and don't reveal the full solution."
	promptExplain    = "Look at my latest result and explain what went wrong (or right) and why. Point me at the cause without rewriting my code."
	promptReview     = "Review my current code for correctness, edge cases and complexity. Reference line numbers, but don't rewrite it for me."
	promptComplexity = "What are the time and space complexities of my current code? Could it be better, and conceptually what would that take?"
	promptSolution   = "I'm explicitly asking for the full solution now. Briefly explain the approach, then give the complete code in my language as a single code block."
)

func timeout(d time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), d)
}

// ---- focus ----

func (m *Model) setFocus(p pane) {
	if p == m.focus {
		return
	}
	if m.mode == modeChat {
		m.mode = modeNormal
		m.input.Blur()
	}
	m.code.ExitInsert()
	m.tests.ExitInsert()
	_ = m.saveAll(false)
	m.focus = p
	if p == paneDesc || p == paneChat || p == paneEditor {
		m.main = p
	}
}

func (m *Model) setAutoPairs(on bool) {
	m.code.AutoPairs, m.tests.AutoPairs = on, on
}

func (m *Model) cycleFocus(d int) {
	m.setFocus(pane((int(m.focus) + d + int(paneCount)) % int(paneCount)))
}

var wideNeighbors = map[pane]map[string]pane{
	paneProblems: {"l": paneDesc, "j": paneHistory},
	paneHistory:  {"k": paneProblems, "l": paneChat},
	paneDesc:     {"h": paneProblems, "j": paneChat, "l": paneEditor},
	paneChat:     {"h": paneHistory, "k": paneDesc, "l": paneResult},
	paneEditor:   {"h": paneDesc, "j": paneResult},
	paneResult:   {"k": paneEditor, "h": paneChat},
}

func (m *Model) moveFocus(dir string) {
	if m.w >= wideMin {
		if p, ok := wideNeighbors[m.focus][dir]; ok {
			m.setFocus(p)
		}
		return
	}
	isMain := m.focus == paneDesc || m.focus == paneChat || m.focus == paneEditor
	switch {
	case m.focus == paneProblems && dir == "l", m.focus == paneResult && dir == "k":
		m.setFocus(m.main)
	case m.focus == paneProblems && dir == "j":
		m.setFocus(paneHistory)
	case m.focus == paneHistory && dir == "k":
		m.setFocus(paneProblems)
	case m.focus == paneHistory && dir == "l", isMain && dir == "j":
		m.setFocus(paneResult)
	case isMain && dir == "h":
		m.setFocus(paneProblems)
	case m.focus == paneResult && dir == "h":
		m.setFocus(paneHistory)
	}
}

// ---- problems ----

func (m *Model) fetchProblems() tea.Cmd {
	lc, st := m.lc, m.st
	return func() tea.Msg {
		ctx, cancel := timeout(60 * time.Second)
		defer cancel()
		probs, err := lc.Problems(ctx)
		if err == nil {
			_ = st.SaveProblems(probs, time.Now())
		}
		return problemsMsg{probs: probs, err: err}
	}
}

func (m *Model) onProblems(msg problemsMsg) tea.Cmd {
	m.loadingList = false
	if msg.err != nil {
		return m.notifyErr("problem list", msg.err)
	}
	var sel string
	if p := m.selectedProblem(); p != nil {
		sel = p.Slug
	}
	m.setProblems(msg.probs)
	if sel != "" {
		m.revealProblem(sel)
	}
	return nil
}

func (m *Model) startSearch() tea.Cmd {
	m.setFocus(paneProblems)
	m.mode = modeSearch
	m.search.SetValue(m.query)
	m.search.CursorEnd()
	return m.search.Focus()
}

func (m *Model) cycleDifficulty() {
	m.diffFilter = (m.diffFilter + 1) % len(diffNames)
	m.refilter()
}

func (m *Model) cycleStatus() {
	m.statFilter = (m.statFilter + 1) % len(statNames)
	m.refilter()
}

func (m *Model) clearFilters() {
	m.query, m.diffFilter, m.statFilter, m.tagFilter, m.list = "", 0, 0, "", nil
	m.refilter()
	if m.q != nil {
		m.revealProblem(m.q.Slug)
	}
}

func (m *Model) pickProblem() tea.Cmd {
	if len(m.problems) == 0 {
		return m.notify("warn", "problem list not loaded yet")
	}
	items := make([]pickItem, len(m.problems))
	for i, p := range m.problems {
		hint := difficultyStyle(p.Difficulty).Render(p.Difficulty)
		if p.Status == "ac" {
			hint = sGreen.Render("✓ ") + hint
		}
		items[i] = pickItem{label: problemLabel(p), hint: hint, value: p.Slug}
	}
	m.overlay = newPicker("Find problem", items, "", func(m *Model, it pickItem) tea.Cmd {
		return m.openProblem(it.value)
	})
	return nil
}

func (m *Model) pickTag() tea.Cmd {
	counts := map[string]int{}
	for _, p := range m.problems {
		for _, t := range p.Tags {
			counts[t]++
		}
	}
	tags := make([]string, 0, len(counts))
	for t := range counts {
		tags = append(tags, t)
	}
	sort.Strings(tags)
	items := []pickItem{{label: "(any tag)", value: ""}}
	for _, t := range tags {
		items = append(items, pickItem{label: t, value: t, hint: sDim.Render(fmt.Sprint(counts[t]))})
	}
	m.overlay = newPicker("Filter by tag", items, "", func(m *Model, it pickItem) tea.Cmd {
		m.tagFilter = it.value
		m.refilter()
		m.setFocus(paneProblems)
		return nil
	})
	return nil
}

func (m *Model) randomProblem(diff string) tea.Cmd {
	var pool []int
	for _, i := range m.filtered {
		p := m.problems[i]
		if p.PaidOnly && !m.premium {
			continue
		}
		if diff != "" && !strings.EqualFold(p.Difficulty, diff) {
			continue
		}
		pool = append(pool, i)
	}
	if len(pool) == 0 {
		return m.notify("warn", "no matching problems")
	}
	return m.openProblem(m.problems[pool[rand.IntN(len(pool))]].Slug)
}

// openProblem loads a problem by number or slug.
func (m *Model) openProblem(ref string) tea.Cmd {
	slug := ref
	if i, ok := m.findProblem(ref); ok {
		slug = m.problems[i].Slug
	} else if isDigits(ref) {
		return m.notify("warn", "problem "+ref+" not found in the list")
	}
	if m.q != nil && m.q.Slug == slug {
		m.setFocus(paneEditor)
		return nil
	}
	saveCmd := m.saveAll(false)
	m.loadingQ = slug
	if q, ok := m.st.LoadQuestion(slug); ok {
		return tea.Batch(saveCmd, func() tea.Msg { return questionMsg{slug: slug, q: q} })
	}
	return tea.Batch(saveCmd, m.fetchQuestion(slug), m.startSpin())
}

func (m *Model) fetchQuestion(slug string) tea.Cmd {
	lc, st := m.lc, m.st
	return func() tea.Msg {
		ctx, cancel := timeout(30 * time.Second)
		defer cancel()
		q, err := lc.Question(ctx, slug)
		if err == nil {
			_ = st.SaveQuestion(q)
		}
		return questionMsg{slug: slug, q: q, err: err}
	}
}

func (m *Model) reloadProblem() tea.Cmd {
	if m.q == nil {
		return nil
	}
	saveCmd := m.saveAll(false)
	m.loadingQ = m.q.Slug
	return tea.Batch(saveCmd, m.fetchQuestion(m.q.Slug), m.startSpin())
}

func (m *Model) onQuestion(msg questionMsg) tea.Cmd {
	if msg.slug != m.loadingQ {
		return nil // superseded by another open
	}
	m.loadingQ = ""
	if msg.err != nil {
		return m.notifyErr("open "+msg.slug, msg.err)
	}
	q := msg.q
	m.q = q
	m.descMD = htmlToMarkdown(q.Content)
	viewHTML, urls, widths := extractImages(q.Content)
	m.descView = htmlToMarkdown(viewHTML)
	m.qImages = urls
	maps.Copy(m.imgWidths, widths)
	m.descLines, m.descScroll = nil, 0

	lang := m.state.ProblemLang[q.Slug]
	if _, ok := q.Snippet(lang); !ok {
		lang = m.lang
	}
	if _, ok := q.Snippet(lang); !ok {
		lang = m.cfg.Language
	}
	if _, ok := q.Snippet(lang); !ok && len(q.CodeSnippets) > 0 {
		lang = q.CodeSnippets[0].LangSlug
	}
	m.lang = lang
	m.loadCode()

	tests, ok := m.st.LoadTestcases(q.Slug)
	if !ok {
		tests = q.ExampleTestcases()
	}
	m.tests.SetText(tests)
	m.testsSaved = m.tests.Version()

	m.localHist = m.st.LoadHistory(q.Slug)
	m.remoteHist = nil
	m.histCursor, m.histOffset = 0, 0
	m.rebuildHistory()
	m.shown = nil
	for _, e := range m.localHist {
		if e.Kind != "draft" {
			m.shown = fromEntry(e)
			break
		}
	}
	m.resultScroll = 0

	m.state.LastProblem = q.Slug
	_ = m.st.SaveState(m.state)
	m.revealProblem(q.Slug)
	if m.focus == paneProblems {
		m.main = paneEditor
	}
	return tea.Batch(m.loadSubmissions(true), m.fetchImages(urls))
}

func (m *Model) loadCode() {
	q := m.q
	code, ok := m.st.LoadSolution(q.FrontendID, q.Slug, m.lang)
	if !ok {
		if sn, ok := q.Snippet(m.lang); ok {
			code = sn.Code
		}
	}
	m.code.SetText(code)
	m.code.SetLexer(store.Lexer(m.lang))
	m.codeSaved = m.code.Version()
}

// saveAll writes the solution and testcases if they changed.
func (m *Model) saveAll(announce bool) tea.Cmd {
	if m.q == nil {
		return nil
	}
	q := m.q
	if m.code.Version() != m.codeSaved || announce {
		if err := m.st.SaveSolution(q.FrontendID, q.Slug, m.lang, m.code.Text()); err != nil {
			return m.notifyErr("save", err)
		}
		m.codeSaved = m.code.Version()
	}
	if m.tests.Version() != m.testsSaved {
		if err := m.st.SaveTestcases(q.Slug, m.tests.Text()); err != nil {
			return m.notifyErr("save testcases", err)
		}
		m.testsSaved = m.tests.Version()
	}
	if announce {
		return m.notify("ok", "saved "+m.st.SolutionPath(q.FrontendID, q.Slug, m.lang))
	}
	return nil
}

func (m *Model) pickLanguage() tea.Cmd {
	var items []pickItem
	if m.q != nil {
		for _, s := range m.q.CodeSnippets {
			hint := sDim.Render(s.LangSlug)
			if s.LangSlug == m.lang {
				hint = sGreen.Render("● ") + hint
			}
			items = append(items, pickItem{label: s.Lang, hint: hint, value: s.LangSlug})
		}
	} else {
		for _, l := range store.Languages() {
			items = append(items, pickItem{label: l, value: l})
		}
	}
	m.overlay = newPicker("Language", items, "", func(m *Model, it pickItem) tea.Cmd { return m.setLanguage(it.value) })
	return nil
}

func (m *Model) setLanguage(lang string) tea.Cmd {
	if m.q == nil {
		m.lang = lang
		return m.notify("info", "language set to "+lang)
	}
	if _, ok := m.q.Snippet(lang); !ok {
		return m.notify("warn", fmt.Sprintf("%s is not available for this problem", lang))
	}
	saveCmd := m.saveAll(false)
	m.lang = lang
	m.state.ProblemLang[m.q.Slug] = lang
	_ = m.st.SaveState(m.state)
	m.loadCode()
	return tea.Batch(saveCmd, m.notify("info", "language: "+lang))
}

func (m *Model) confirmReset() tea.Cmd {
	if m.q == nil {
		return nil
	}
	m.overlay = &confirm{title: "Reset code", text: "Replace your code with the LeetCode template? (u undoes)", onYes: func(m *Model) tea.Cmd {
		if sn, ok := m.q.Snippet(m.lang); ok {
			m.code.ReplaceText(sn.Code)
		}
		return nil
	}}
	return nil
}

func (m *Model) yankCode() tea.Cmd {
	return tea.Batch(copyToClipboard(m.code.Text()), m.notify("ok", "code copied to clipboard"))
}

func (m *Model) openBrowser() tea.Cmd {
	slug := ""
	if m.focus == paneProblems {
		if p := m.selectedProblem(); p != nil {
			slug = p.Slug
		}
	} else if m.q != nil {
		slug = m.q.Slug
	}
	if slug == "" {
		return nil
	}
	if err := openURL(leetcode.ProblemURL(slug)); err != nil {
		return m.notifyErr("open browser", err)
	}
	return nil
}

func (m *Model) openExternal() tea.Cmd {
	if m.q == nil {
		return m.notify("warn", "open a problem first")
	}
	if cmd := m.saveAll(true); cmd != nil && m.code.Version() != m.codeSaved {
		return cmd
	}
	path := m.st.SolutionPath(m.q.FrontendID, m.q.Slug, m.lang)
	argv := append(m.cfg.EditorCommand(), path)
	c := exec.Command(argv[0], argv[1:]...)
	return tea.ExecProcess(c, func(err error) tea.Msg { return editorDoneMsg{path: path, err: err} })
}

func (m *Model) onEditorDone(msg editorDoneMsg) tea.Cmd {
	if msg.err != nil {
		return m.notifyErr("editor", msg.err)
	}
	if m.q == nil || msg.path != m.st.SolutionPath(m.q.FrontendID, m.q.Slug, m.lang) {
		return nil
	}
	b, err := os.ReadFile(msg.path)
	if err != nil {
		return m.notifyErr("reload", err)
	}
	if string(b) != m.code.Text() {
		m.code.ReplaceText(string(b))
	}
	m.codeSaved = m.code.Version()
	return m.notify("ok", "reloaded "+msg.path)
}

func (m *Model) editConfig() tea.Cmd {
	argv := append(m.cfg.EditorCommand(), m.paths.ConfigFile)
	c := exec.Command(argv[0], argv[1:]...)
	return tea.ExecProcess(c, func(err error) tea.Msg { return configEditedMsg{err} })
}

func (m *Model) onConfigEdited(msg configEditedMsg) tea.Cmd {
	if msg.err != nil {
		return m.notifyErr("editor", msg.err)
	}
	cfg, err := config.Load(m.paths)
	if err != nil {
		return m.notifyErr("config", err)
	}
	invertChanged := cfg.InvertImages != m.cfg.InvertImages
	m.cfg = cfg
	m.setAutoPairs(cfg.AutoPairs)
	if invertChanged {
		m.reprocessImages()
	}
	m.imgVersion++ // images = on/off may have changed
	m.agent.APIKey, m.agent.Model, m.agent.BaseURL = cfg.AI.APIKey, cfg.AI.Model, strings.TrimRight(cfg.AI.BaseURL, "/")
	if cfg.LeetCode.Session != "" && cfg.LeetCode.CSRFToken != "" {
		m.lc.SetAuth(cfg.LeetCode.Session, cfg.LeetCode.CSRFToken)
		return tea.Batch(m.notify("ok", "config reloaded"), m.checkUser())
	}
	return m.notify("ok", "config reloaded")
}

// ---- hints & testcases ----

func (m *Model) revealHint() tea.Cmd {
	if m.q == nil {
		return nil
	}
	n := len(m.q.Hints)
	shown := m.state.HintsShown[m.q.Slug]
	if n == 0 {
		return m.notify("info", "this problem has no official hints")
	}
	if shown >= n {
		return m.notify("info", "all hints revealed")
	}
	m.state.HintsShown[m.q.Slug] = shown + 1
	_ = m.st.SaveState(m.state)
	m.descLines = nil
	m.descScroll = 1 << 30
	return m.notify("info", fmt.Sprintf("hint %d/%d revealed in the description", shown+1, n))
}

func (m *Model) resetTestcases() tea.Cmd {
	if m.q == nil {
		return nil
	}
	m.tests.ReplaceText(m.q.ExampleTestcases())
	m.resultTab = tabTestcases
	return m.notify("info", "testcases reset to examples")
}

func (m *Model) addFailingCase() tea.Cmd {
	for _, e := range m.localHist {
		if e.Result != nil && e.Result.LastTestcase != "" && !e.Result.Accepted() {
			text := strings.TrimRight(m.tests.Text(), "\n") + "\n" + strings.TrimRight(e.Result.LastTestcase, "\n")
			m.tests.ReplaceText(strings.TrimLeft(text, "\n"))
			m.resultTab = tabTestcases
			return m.notify("ok", "added failing testcase")
		}
	}
	return m.notify("info", "no failing submission testcase to add")
}

// ---- judge ----

func (m *Model) requireAuth() tea.Cmd {
	if m.lc.HasAuth() {
		return nil
	}
	return m.notify("error", leetcode.ErrAuth.Error())
}

func (m *Model) runCode() tea.Cmd {
	return m.judge("run")
}

func (m *Model) confirmSubmit() tea.Cmd {
	if m.q == nil {
		return m.notify("warn", "open a problem first")
	}
	m.overlay = &confirm{
		title: "Submit",
		text:  fmt.Sprintf("Submit %s. %s (%s)?", m.q.FrontendID, m.q.Title, m.lang),
		onYes: func(m *Model) tea.Cmd { return m.judge("submit") },
	}
	return nil
}

func (m *Model) judge(kind string) tea.Cmd {
	if m.q == nil {
		return m.notify("warn", "open a problem first")
	}
	if m.running != "" {
		return m.notify("warn", "already "+m.running+"ning")
	}
	if cmd := m.requireAuth(); cmd != nil {
		return cmd
	}
	saveCmd := m.saveAll(false)
	q, lc := m.q, m.lc
	lang, code := m.lang, m.code.Text()
	input := strings.TrimRight(m.tests.Text(), "\n")
	m.running = kind
	m.resultTab = tabResult
	m.resultScroll = 0
	run := func() tea.Msg {
		ctx, cancel := timeout(3 * time.Minute)
		defer cancel()
		var res *leetcode.CheckResult
		var err error
		if kind == "run" {
			res, err = lc.Run(ctx, q, lang, code, input)
		} else {
			res, err = lc.Submit(ctx, q, lang, code)
			input = ""
		}
		return judgeMsg{kind: kind, slug: q.Slug, lang: lang, code: code, input: input, res: res, err: err}
	}
	return tea.Batch(saveCmd, run, m.startSpin())
}

func (m *Model) onJudge(msg judgeMsg) tea.Cmd {
	m.running = ""
	e := store.Entry{Kind: msg.kind, Time: time.Now(), Lang: msg.lang, Code: msg.code, Input: msg.input, Result: msg.res}
	if msg.err != nil {
		e.Error = msg.err.Error()
	}
	hist, err := m.st.PrependHistory(msg.slug, e)
	var cmds []tea.Cmd
	if err != nil {
		cmds = append(cmds, m.notifyErr("history", err))
	}
	if m.q != nil && m.q.Slug == msg.slug {
		m.localHist = hist
		m.histCursor = 0
		m.rebuildHistory()
		m.shown = fromEntry(e)
		m.resultTab = tabResult
		m.resultScroll = 0
	}
	if msg.err != nil {
		if errors.Is(msg.err, leetcode.ErrAuth) {
			m.signedIn = false
		}
		return tea.Batch(append(cmds, m.notifyErr(msg.kind, msg.err))...)
	}
	r := msg.res
	if r.Accepted() {
		text := r.Title()
		if r.StatusRuntime != "" {
			text += " · " + r.StatusRuntime + percentile(r.RuntimePercentile)
		}
		cmds = append(cmds, m.notify("ok", text))
	} else {
		cmds = append(cmds, m.notify("error", r.Title()))
	}
	if msg.kind == "submit" {
		m.markStatus(msg.slug, r.Accepted())
		cmds = append(cmds, m.loadSubmissions(true))
	}
	return tea.Batch(cmds...)
}

func (m *Model) markStatus(slug string, accepted bool) {
	i, ok := m.findProblem(slug)
	if !ok {
		return
	}
	p := &m.problems[i]
	switch {
	case accepted:
		p.Status = "ac"
	case p.Status == "":
		p.Status = "notac"
	default:
		return
	}
	probs, st := append([]leetcode.Problem(nil), m.problems...), m.st
	go func() {
		_, fetched := st.LoadProblems()
		_ = st.SaveProblems(probs, fetched)
	}()
}

// ---- submissions / history ----

func (m *Model) fetchSubmissions() tea.Cmd { return m.loadSubmissions(false) }

func (m *Model) loadSubmissions(silent bool) tea.Cmd {
	if m.q == nil || !m.lc.HasAuth() {
		if silent {
			return nil
		}
		return m.requireAuth()
	}
	slug, lc := m.q.Slug, m.lc
	return func() tea.Msg {
		ctx, cancel := timeout(20 * time.Second)
		defer cancel()
		subs, err := lc.Submissions(ctx, slug)
		if silent && err != nil {
			err = nil
			subs = nil
		}
		return submissionsMsg{slug: slug, subs: subs, err: err}
	}
}

func (m *Model) onSubmissions(msg submissionsMsg) tea.Cmd {
	if msg.err != nil {
		return m.notifyErr("submissions", msg.err)
	}
	if m.q == nil || m.q.Slug != msg.slug {
		return nil
	}
	m.remoteHist = msg.subs
	m.rebuildHistory()
	return nil
}

func (m *Model) selectedHist() *histItem {
	if m.histCursor < 0 || m.histCursor >= len(m.hist) {
		return nil
	}
	return &m.hist[m.histCursor]
}

// openHistory shows the selected entry's result and loads its code into the
// editor (undoable). Focus stays in History so entries can be flipped through.
func (m *Model) openHistory() tea.Cmd {
	it := m.selectedHist()
	if it == nil {
		return nil
	}
	if it.local != nil {
		e := *it.local
		m.histReq = ""
		if e.Kind != "draft" {
			m.shown = fromEntry(e)
			m.resultTab, m.resultScroll = tabResult, 0
		}
		return m.loadCodeFrom(e.Lang, e.Code)
	}
	id := it.remote.ID
	m.histReq = id
	if d, ok := m.subDetails[id]; ok {
		return m.applySubmission(d)
	}
	lc, slug := m.lc, m.q.Slug
	return tea.Batch(m.notify("info", "fetching submission "+id+"…"), func() tea.Msg {
		ctx, cancel := timeout(20 * time.Second)
		defer cancel()
		d, err := lc.SubmissionDetail(ctx, id)
		return submissionCodeMsg{id: id, slug: slug, detail: d, err: err}
	})
}

func (m *Model) onSubmissionDetail(msg submissionCodeMsg) tea.Cmd {
	if msg.err != nil {
		return m.notifyErr("submission", msg.err)
	}
	m.subDetails[msg.id] = msg.detail
	// Ignore responses for an entry the user has since moved away from.
	if m.q == nil || m.q.Slug != msg.slug || m.histReq != msg.id {
		return nil
	}
	return m.applySubmission(msg.detail)
}

func (m *Model) applySubmission(d *leetcode.SubmissionDetail) tea.Cmd {
	m.shown = &resultView{Kind: "remote", When: time.Unix(d.Timestamp, 0), Lang: d.Lang.Name, Res: d.AsCheckResult()}
	m.resultTab, m.resultScroll = tabResult, 0
	return m.loadCodeFrom(d.Lang.Name, d.Code)
}

func (m *Model) loadCodeFrom(lang, code string) tea.Cmd {
	if lang == m.lang && code == m.code.Text() {
		return nil
	}
	m.snapshotDraft()
	var cmd tea.Cmd
	if lang != "" && lang != m.lang {
		cmd = m.setLanguage(lang)
	}
	if code == m.code.Text() {
		return cmd
	}
	m.code.ReplaceText(code)
	return tea.Batch(cmd, m.notify("ok", "loaded that code into the editor (u in editor to undo)"))
}

// snapshotDraft records the editor's code as a "draft" history entry before
// it is replaced, unless it is already recoverable (template, a history
// entry, or a fetched submission). Undo alone doesn't survive language
// switches or restarts.
func (m *Model) snapshotDraft() {
	cur := m.code.Text()
	if m.q == nil || strings.TrimSpace(cur) == "" {
		return
	}
	if sn, ok := m.q.Snippet(m.lang); ok && sn.Code == cur {
		return
	}
	for _, e := range m.localHist {
		if e.Code == cur {
			return
		}
	}
	for _, d := range m.subDetails {
		if d.Code == cur {
			return
		}
	}
	hist, err := m.st.PrependHistory(m.q.Slug, store.Entry{Kind: "draft", Time: time.Now(), Lang: m.lang, Code: cur})
	if err != nil {
		return
	}
	m.localHist = hist
	m.rebuildHistory()
	m.histCursor++ // the draft lands on top; keep the cursor on the same entry
}

// ---- auth ----

func (m *Model) importCookies(browser string, manual bool) tea.Cmd {
	return func() tea.Msg {
		c, err := auth.Import(browser)
		return cookiesMsg{c: c, err: err, manual: manual}
	}
}

func (m *Model) onCookies(msg cookiesMsg) tea.Cmd {
	if msg.err != nil {
		if msg.manual {
			return m.notifyErr("cookie import", msg.err)
		}
		return m.notify("warn", "LeetCode cookies not imported ("+msg.err.Error()+"). <space>Li to retry, <space>Lp to paste.")
	}
	m.lc.SetAuth(msg.c.Session, msg.c.CSRF)
	_ = m.st.SaveAuth(store.Auth{Session: msg.c.Session, CSRFToken: msg.c.CSRF, Source: msg.c.Source, ImportedAt: time.Now()})
	return tea.Batch(m.notify("ok", "imported LeetCode session from "+msg.c.Source), m.checkUser())
}

func (m *Model) pickBrowser() tea.Cmd {
	items := []pickItem{{label: "Auto (try all)", value: "auto"}}
	for _, b := range auth.Browsers {
		items = append(items, pickItem{label: b.Name, value: b.Key})
	}
	m.overlay = newPicker("Import cookies from", items, "", func(m *Model, it pickItem) tea.Cmd {
		return tea.Batch(m.notify("info", "importing cookies (macOS may ask for keychain access)…"), m.importCookies(it.value, true))
	})
	return nil
}

func (m *Model) promptCookies() tea.Cmd {
	m.overlay = newPrompt("LeetCode login", "Paste the LEETCODE_SESSION cookie (devtools → Application → Cookies → leetcode.com).", "", true,
		func(m *Model, session string) tea.Cmd {
			if session == "" {
				return nil
			}
			m.overlay = newPrompt("LeetCode login", "Paste the csrftoken cookie.", "", true, func(m *Model, csrf string) tea.Cmd {
				if csrf == "" {
					return nil
				}
				m.lc.SetAuth(session, csrf)
				_ = m.st.SaveAuth(store.Auth{Session: session, CSRFToken: csrf, Source: "manual", ImportedAt: time.Now()})
				return m.checkUser()
			})
			return nil
		})
	return nil
}

func (m *Model) signOut() tea.Cmd {
	m.lc.SetAuth("", "")
	_ = m.st.ClearAuth()
	m.signedIn, m.username, m.premium = false, "", false
	return m.notify("info", "signed out (stored cookies removed)")
}

func (m *Model) checkUser() tea.Cmd {
	lc := m.lc
	return func() tea.Msg {
		ctx, cancel := timeout(20 * time.Second)
		defer cancel()
		st, err := lc.UserStatus(ctx)
		return userStatusMsg{st: st, err: err}
	}
}

func (m *Model) onUserStatus(msg userStatusMsg) tea.Cmd {
	if msg.err != nil {
		return m.notifyErr("account", msg.err)
	}
	was := m.signedIn
	m.signedIn, m.username, m.premium = msg.st.IsSignedIn, msg.st.Username, msg.st.IsPremium
	if !m.signedIn {
		if m.lc.HasAuth() && !m.reimported && m.cfg.LeetCode.Browser != "none" {
			m.reimported = true
			return tea.Batch(m.notify("warn", "LeetCode session expired; re-importing cookies…"), m.importCookies(m.cfg.LeetCode.Browser, false))
		}
		return m.notify("warn", "not signed in to LeetCode — <space>Li import cookies, <space>Lp paste")
	}
	if was {
		return m.notify("ok", "signed in as "+m.username)
	}
	m.plans, m.myLists = nil, nil // refetch lists with the signed-in session
	cmds := []tea.Cmd{m.notify("ok", "signed in as "+m.username), m.loadSubmissions(true)}
	if !m.loadingList {
		m.loadingList = true
		cmds = append(cmds, m.fetchProblems(), m.startSpin()) // refresh solved/attempted status
	}
	return tea.Batch(cmds...)
}

// ---- AI tutor ----

func (m *Model) startChat() tea.Cmd {
	m.setFocus(paneChat)
	m.mode = modeChat
	return m.input.Focus()
}

func (m *Model) aiContext() ai.Context {
	ctx := ai.Context{Language: m.lang, Code: m.code.Text(), Testcases: m.tests.Text()}
	if m.q == nil {
		return ctx
	}
	q := m.q
	ctx.ProblemTitle, ctx.ProblemID, ctx.Difficulty = q.Title, q.FrontendID, q.Difficulty
	ctx.Tags = q.TagNames()
	ctx.Description = m.descMD
	for _, h := range q.Hints {
		ctx.Hints = append(ctx.Hints, htmlToMarkdown(h))
	}
	params := q.ParamNames()
	for _, it := range m.hist {
		if len(ctx.Results) >= 8 {
			break
		}
		if it.local != nil && it.local.Kind == "draft" {
			continue
		}
		if it.local != nil {
			ctx.Results = append(ctx.Results, resultPlain(fromEntry(*it.local), params))
		} else {
			s := it.remote
			ctx.Results = append(ctx.Results, fmt.Sprintf("remote submission %s (%s) at %s: %s, runtime %s, memory %s",
				s.ID, s.Lang, it.when.Local().Format(time.RFC822), s.StatusDisplay, s.Runtime, s.Memory))
		}
	}
	return ctx
}

func (m *Model) sendChat(text string) tea.Cmd {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	c := m.chat()
	if c.streaming {
		return m.notify("warn", "the tutor is still answering (<space>as to stop)")
	}
	slug := ""
	if m.q != nil {
		slug = m.q.Slug
	}
	c.entries = append(c.entries, &chatEntry{role: "user", text: text}, &chatEntry{role: "assistant"})
	c.api = append(c.api, ai.Message{Role: "user", Content: text})
	c.streaming, c.follow = true, true
	ctx, cancel := context.WithCancel(context.Background())
	c.cancel = cancel
	ch := make(chan ai.Event, 64)
	go m.agent.Run(ctx, append([]ai.Message(nil), c.api...), m.aiContext(), ch)
	if m.w < wideMin && m.focus != paneChat {
		m.main = paneChat
	}
	return tea.Batch(waitAI(slug, ch), m.startSpin())
}

func waitAI(slug string, ch <-chan ai.Event) tea.Cmd {
	return func() tea.Msg {
		ev, ok := <-ch
		if !ok {
			return aiClosedMsg{slug}
		}
		return aiMsg{slug: slug, ev: ev, ch: ch}
	}
}

func (c *chatState) last() *chatEntry {
	if len(c.entries) == 0 {
		return nil
	}
	return c.entries[len(c.entries)-1]
}

func (c *chatState) dropEmptyAssistant() {
	if l := c.last(); l != nil && l.role == "assistant" && strings.TrimSpace(l.text) == "" {
		c.entries = c.entries[:len(c.entries)-1]
	}
}

func (m *Model) onAI(msg aiMsg) tea.Cmd {
	c, ok := m.chats[msg.slug]
	if !ok {
		return waitAI(msg.slug, msg.ch) // chat cleared; drain
	}
	switch msg.ev.Kind {
	case ai.EventDelta:
		l := c.last()
		if l == nil || l.role != "assistant" {
			l = &chatEntry{role: "assistant"}
			c.entries = append(c.entries, l)
		}
		l.text += msg.ev.Text
	case ai.EventTool:
		c.dropEmptyAssistant()
		if l := c.last(); l != nil && l.role == "assistant" {
			l.cacheLines = nil
		}
		c.entries = append(c.entries, &chatEntry{role: "tool", text: msg.ev.Text})
	case ai.EventDone:
		c.api = msg.ev.Messages
	case ai.EventError:
		c.dropEmptyAssistant()
		text := msg.ev.Err.Error()
		if errors.Is(msg.ev.Err, context.Canceled) {
			text = "stopped"
		}
		c.entries = append(c.entries, &chatEntry{role: "error", text: text})
	}
	return waitAI(msg.slug, msg.ch)
}

func (m *Model) onAIClosed(msg aiClosedMsg) tea.Cmd {
	c, ok := m.chats[msg.slug]
	if !ok {
		return nil
	}
	c.streaming, c.cancel = false, nil
	c.dropEmptyAssistant()
	for _, e := range c.entries {
		e.cacheLines = nil
	}
	return nil
}

func (m *Model) stopChat() tea.Cmd {
	if c := m.chat(); c.cancel != nil {
		c.cancel()
	}
	return nil
}

func (m *Model) clearChat() tea.Cmd {
	c := m.chat()
	if c.cancel != nil {
		c.cancel()
	}
	slug := ""
	if m.q != nil {
		slug = m.q.Slug
	}
	delete(m.chats, slug)
	return m.notify("info", "chat cleared")
}

func (m *Model) applyCodeBlock() tea.Cmd {
	if m.q == nil {
		return m.notify("warn", "open a problem first")
	}
	c := m.chat()
	for i := len(c.entries) - 1; i >= 0; i-- {
		e := c.entries[i]
		if e.role != "assistant" {
			continue
		}
		if code, ok := ai.LastCodeBlock(e.text); ok {
			m.code.ReplaceText(code)
			m.setFocus(paneEditor)
			return m.notify("ok", "applied code block to editor (u to undo)")
		}
	}
	return m.notify("warn", "no code block in the tutor's replies")
}

func (m *Model) promptModel() tea.Cmd {
	m.overlay = newPrompt("AI model", "OpenRouter model id for this session (set [ai] model in config to persist).", m.agent.Model, false,
		func(m *Model, v string) tea.Cmd {
			if v == "" {
				return nil
			}
			m.agent.Model = v
			return m.notify("ok", "model: "+v)
		})
	return nil
}

func (m *Model) showHelp() tea.Cmd {
	m.overlay = &helpView{}
	return nil
}

func (m *Model) toggleInvertImages() tea.Cmd {
	m.cfg.InvertImages = !m.cfg.InvertImages
	m.reprocessImages()
	state := "original colors"
	if m.cfg.InvertImages {
		state = "recolored for dark theme"
	}
	return m.notify("info", "images: "+state+" (set invert_images in config to persist)")
}

func (m *Model) quit() tea.Cmd {
	for _, c := range m.chats {
		if c.cancel != nil {
			c.cancel()
		}
	}
	_ = m.saveAll(false)
	_ = m.st.SaveState(m.state)
	m.closeVoice() // wait so the model never outlives leetbub
	return tea.Sequence(m.deleteImages(), tea.Quit)
}
