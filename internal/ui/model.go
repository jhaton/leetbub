// Package ui is the Bubble Tea front-end: lazygit-style panes with LazyVim
// style leader-key menus.
package ui

import (
	"context"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/jhaton/leetbub/internal/ai"
	"github.com/jhaton/leetbub/internal/auth"
	"github.com/jhaton/leetbub/internal/config"
	"github.com/jhaton/leetbub/internal/editor"
	"github.com/jhaton/leetbub/internal/leetcode"
	"github.com/jhaton/leetbub/internal/store"
	"github.com/jhaton/leetbub/internal/voice"
)

type pane int

const (
	paneProblems pane = iota
	paneHistory
	paneDesc
	paneChat
	paneEditor
	paneResult
	paneCount
)

var paneNames = [...]string{"Problems", "History", "Description", "Tutor", "Editor", "Testcases"}

type mode int

const (
	modeNormal  mode = iota
	modeSearch       // typing in the problem filter
	modeChat         // typing a tutor message
	modeCommand      // ':' command line
)

const (
	tabTestcases = 0
	tabResult    = 1
)

type chatEntry struct {
	role string // user, assistant, tool, error
	text string
	// rendered cache for finished entries
	cacheW     int
	cacheLines []string
}

type chatState struct {
	entries   []*chatEntry
	api       []ai.Message
	streaming bool
	cancel    context.CancelFunc
	scroll    int
	follow    bool
}

// histItem is a row in the History pane: a local run/submit or a remote submission.
type histItem struct {
	local  *store.Entry
	remote *leetcode.Submission
	when   time.Time
}

type toast struct {
	id    int
	text  string
	level string // info, ok, warn, error
}

type Model struct {
	cfg   *config.Config
	paths config.Paths
	st    *store.Store
	lc    *leetcode.Client
	agent *ai.Client
	state store.State

	w, h  int
	focus pane
	main  pane // which of desc/chat/editor occupies the main slot in narrow layouts
	zoom  bool
	mode  mode

	// problems
	problems    []leetcode.Problem
	filtered    []int
	matches     map[int][]int
	probCursor  int
	probOffset  int
	search      textinput.Model
	query       string
	diffFilter  int // 0 all, 1 easy, 2 medium, 3 hard
	statFilter  int // 0 all, 1 todo, 2 solved, 3 attempted
	tagFilter   string
	loadingList bool
	slugIdx     map[string]int

	// problem lists (user favorites and study plans)
	plans             []leetcode.ProblemList
	myLists           []leetcode.ProblemList
	listDetails       map[string]*leetcode.ListDetail
	list              *activeList
	listPickerPending bool
	listPickerQuery   string

	// current problem
	q          *leetcode.Question
	loadingQ   string
	lang       string
	descMD     string // problem markdown for the AI (images as links)
	descView   string // markdown rendered in the pane (images as markers)
	descLines  []string
	descW      int
	descVer    int
	descScroll int

	code       *editor.Editor
	codeSaved  int
	tests      *editor.Editor
	testsSaved int

	resultTab    int
	shown        *resultView
	resultScroll int

	localHist  []store.Entry
	remoteHist []leetcode.Submission
	hist       []histItem
	histCursor int
	histOffset int
	histReq    string // remote submission id the user last opened
	subDetails map[string]*leetcode.SubmissionDetail

	running string // "run", "submit" or ""

	chats map[string]*chatState
	input textinput.Model

	cmdline textinput.Model

	leader      []string
	leaderShown bool
	leaderSeq   int

	overlay overlay

	toasts  []toast
	toastID int

	signedIn bool
	username string
	premium  bool
	// reimported guards against looping cookie re-imports when a session is rejected.
	reimported bool
	spin       int
	spinning   bool

	// inline images (kitty graphics protocol)
	images     map[string]*imageState
	imgWidths  map[string]int
	qImages    []string // image URLs of the open problem, in order
	kittyOK    bool
	cellAspect float64 // cell width / height in pixels
	kittyIDs   []int   // allocated image ids, oldest first
	imgVersion int

	// optional PersonaPlex voice tutor
	voice      *voice.Session
	voiceGen   int
	voiceState string // "", "loading", "live"
	voiceName  string // preset of the current session
	// stopped sessions that may still be shutting down; quit waits for them
	voiceRetired []*voice.Session
}

// ---- messages ----

type (
	problemsMsg struct {
		probs []leetcode.Problem
		err   error
	}
	questionMsg struct {
		slug string
		q    *leetcode.Question
		err  error
	}
	cookiesMsg struct {
		c      auth.Cookies
		err    error
		manual bool
	}
	userStatusMsg struct {
		st  leetcode.UserStatus
		err error
	}
	judgeMsg struct {
		kind, slug, lang, code, input string
		res                           *leetcode.CheckResult
		err                           error
	}
	submissionsMsg struct {
		slug string
		subs []leetcode.Submission
		err  error
	}
	submissionCodeMsg struct {
		id, slug string
		detail   *leetcode.SubmissionDetail
		err      error
	}
	aiMsg struct {
		slug string
		ev   ai.Event
		ch   <-chan ai.Event
	}
	aiClosedMsg   struct{ slug string }
	editorDoneMsg struct {
		path string
		err  error
	}
	configEditedMsg struct{ err error }
	toastExpireMsg  struct{ id int }
	leaderShowMsg   struct{ seq int }
	spinMsg         struct{}
)

// New builds the initial model.
func New(cfg *config.Config, paths config.Paths) *Model {
	st := store.New(cfg.SolutionsDir, paths.DataDir, paths.CacheDir)
	m := &Model{
		cfg:         cfg,
		paths:       paths,
		st:          st,
		agent:       ai.NewClient(cfg.AI.APIKey, cfg.AI.Model, cfg.AI.BaseURL),
		state:       st.LoadState(),
		focus:       paneProblems,
		main:        paneEditor,
		lang:        cfg.Language,
		code:        editor.New(),
		tests:       editor.New(),
		chats:       map[string]*chatState{},
		matches:     map[int][]int{},
		images:      map[string]*imageState{},
		imgWidths:   map[string]int{},
		subDetails:  map[string]*leetcode.SubmissionDetail{},
		listDetails: map[string]*leetcode.ListDetail{},
	}
	m.tests.RelNumbers = false
	m.setAutoPairs(cfg.AutoPairs)

	session, csrf := cfg.LeetCode.Session, cfg.LeetCode.CSRFToken
	if session == "" || csrf == "" {
		if a, ok := st.LoadAuth(); ok {
			session, csrf = a.Session, a.CSRFToken
		}
	}
	m.lc = leetcode.New(session, csrf)

	m.search = newInput("/ ", "filter by number or name")
	m.input = newInput("› ", "ask the tutor… (enter to send, esc to leave)")
	m.cmdline = newInput(":", "")

	probs, _ := st.LoadProblems()
	m.setProblems(probs)
	return m
}

func newInput(prompt, placeholder string) textinput.Model {
	ti := textinput.New()
	ti.Prompt = prompt
	ti.Placeholder = placeholder
	s := textinput.DefaultDarkStyles()
	s.Focused.Prompt = lipgloss.NewStyle().Foreground(cOrange)
	s.Blurred.Prompt = lipgloss.NewStyle().Foreground(cComment)
	s.Focused.Text = lipgloss.NewStyle().Foreground(cFg)
	s.Blurred.Text = lipgloss.NewStyle().Foreground(cFgDark)
	s.Focused.Placeholder = lipgloss.NewStyle().Foreground(cComment)
	s.Blurred.Placeholder = lipgloss.NewStyle().Foreground(cComment)
	ti.SetStyles(s)
	return ti
}

func (m *Model) Init() tea.Cmd {
	cmds := []tea.Cmd{tea.RequestWindowSize, m.probeTerminal()}
	_, fetched := m.st.LoadProblems()
	if len(m.problems) == 0 || time.Since(fetched) > 24*time.Hour {
		m.loadingList = true
		cmds = append(cmds, m.fetchProblems())
	}
	if m.lc.HasAuth() {
		cmds = append(cmds, m.checkUser())
	} else if m.cfg.LeetCode.Browser != "none" {
		cmds = append(cmds, m.importCookies(m.cfg.LeetCode.Browser, false))
	}
	if m.state.LastProblem != "" {
		cmds = append(cmds, m.openProblem(m.state.LastProblem))
	}
	cmds = append(cmds, m.startSpin())
	return tea.Batch(cmds...)
}

func (m *Model) chat() *chatState {
	slug := ""
	if m.q != nil {
		slug = m.q.Slug
	}
	return m.chatFor(slug)
}

func (m *Model) chatFor(slug string) *chatState {
	c, ok := m.chats[slug]
	if !ok {
		c = &chatState{follow: true}
		m.chats[slug] = c
	}
	return c
}

func (m *Model) busy() bool {
	if m.running != "" || m.loadingQ != "" || m.loadingList || m.voiceState == "loading" {
		return true
	}
	for _, c := range m.chats {
		if c.streaming {
			return true
		}
	}
	return false
}

func (m *Model) startSpin() tea.Cmd {
	if m.spinning || !m.busy() {
		return nil
	}
	m.spinning = true
	return tea.Tick(90*time.Millisecond, func(time.Time) tea.Msg { return spinMsg{} })
}

var spinFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

func (m *Model) spinner() string { return spinFrames[m.spin%len(spinFrames)] }

func (m *Model) notify(level, text string) tea.Cmd {
	m.toastID++
	id := m.toastID
	m.toasts = append(m.toasts, toast{id: id, text: text, level: level})
	if len(m.toasts) > 4 {
		m.toasts = m.toasts[len(m.toasts)-4:]
	}
	d := 3 * time.Second
	if level == "error" || level == "warn" {
		d = 7 * time.Second
	}
	return tea.Tick(d, func(time.Time) tea.Msg { return toastExpireMsg{id} })
}

func (m *Model) notifyErr(prefix string, err error) tea.Cmd {
	return m.notify("error", prefix+": "+err.Error())
}

// ---- problem list filtering ----

var diffNames = []string{"All", "Easy", "Medium", "Hard"}
var statNames = []string{"All", "Todo", "Solved", "Attempted"}

func (m *Model) refilter() {
	q := strings.TrimSpace(m.query)
	if m.mode == modeSearch {
		q = strings.TrimSpace(m.search.Value())
	}
	var base []int
	for _, i := range m.listOrder() {
		p := m.problems[i]
		if m.diffFilter > 0 && !strings.EqualFold(p.Difficulty, diffNames[m.diffFilter]) {
			continue
		}
		if m.tagFilter != "" && !slices.Contains(p.Tags, m.tagFilter) {
			continue
		}
		switch m.statFilter {
		case 1:
			if p.Status != "" {
				continue
			}
		case 2:
			if p.Status != "ac" {
				continue
			}
		case 3:
			if p.Status != "notac" {
				continue
			}
		}
		base = append(base, i)
	}
	m.matches = map[int][]int{}
	if q == "" {
		m.filtered = base
	} else {
		m.filtered = matchProblems(m.problems, base, q, m.matches)
	}
	m.probCursor = clampScroll(m.probCursor, len(m.filtered), 1)
}

func (m *Model) selectedProblem() *leetcode.Problem {
	if m.probCursor < 0 || m.probCursor >= len(m.filtered) {
		return nil
	}
	return &m.problems[m.filtered[m.probCursor]]
}

func (m *Model) findProblem(idOrSlug string) (int, bool) {
	for i, p := range m.problems {
		if p.ID == idOrSlug || p.Slug == idOrSlug {
			return i, true
		}
	}
	return 0, false
}

// revealProblem moves the list cursor to the given problem if it is visible.
func (m *Model) revealProblem(slug string) {
	for i, idx := range m.filtered {
		if m.problems[idx].Slug == slug {
			m.probCursor = i
			return
		}
	}
}

// ---- history ----

func (m *Model) rebuildHistory() {
	m.hist = m.hist[:0]
	seen := map[string]bool{}
	for i := range m.localHist {
		e := &m.localHist[i]
		if e.Result != nil && e.Kind == "submit" && e.Result.SubmissionID != "" {
			seen[e.Result.SubmissionID] = true
		}
		m.hist = append(m.hist, histItem{local: e, when: e.Time})
	}
	for i := range m.remoteHist {
		s := &m.remoteHist[i]
		if seen[s.ID] {
			continue
		}
		m.hist = append(m.hist, histItem{remote: s, when: parseUnix(s.Timestamp)})
	}
	sortHist(m.hist)
	m.histCursor = clampScroll(m.histCursor, len(m.hist), 1)
}
