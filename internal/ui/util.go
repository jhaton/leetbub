package ui

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/sahilm/fuzzy"

	"github.com/jhaton/leetbub/internal/leetcode"
)

// copyToClipboard copies text with the OS clipboard tool, falling back to
// OSC 52 (the terminal sets the clipboard) over SSH or without a tool.
func copyToClipboard(text string) tea.Cmd {
	return func() tea.Msg {
		if os.Getenv("SSH_TTY") == "" {
			for _, argv := range clipboardCommands() {
				if _, err := exec.LookPath(argv[0]); err != nil {
					continue
				}
				c := exec.Command(argv[0], argv[1:]...)
				c.Stdin = strings.NewReader(text)
				if c.Run() == nil {
					return nil
				}
			}
		}
		return tea.SetClipboard(text)()
	}
}

func clipboardCommands() [][]string {
	switch runtime.GOOS {
	case "darwin":
		return [][]string{{"pbcopy"}}
	case "linux":
		var cmds [][]string
		if os.Getenv("WAYLAND_DISPLAY") != "" {
			cmds = append(cmds, []string{"wl-copy"})
		}
		return append(cmds, []string{"xclip", "-selection", "clipboard"}, []string{"xsel", "--clipboard", "--input"})
	}
	return nil
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// matchProblems filters base (indices into probs) by q. Numeric queries match
// problem numbers first; others are fuzzy-matched against "id title".
// Matched title byte offsets are written to matches.
func matchProblems(probs []leetcode.Problem, base []int, q string, matches map[int][]int) []int {
	if isDigits(q) {
		var exact, prefix, title []int
		for _, i := range base {
			p := probs[i]
			switch {
			case p.ID == q:
				exact = append(exact, i)
			case strings.HasPrefix(p.ID, q):
				prefix = append(prefix, i)
			case strings.Contains(p.Title, q):
				title = append(title, i)
			}
		}
		return append(append(exact, prefix...), title...)
	}
	titles := make([]string, len(base))
	for j, i := range base {
		titles[j] = probs[i].Title
	}
	res := fuzzy.Find(q, titles)
	out := make([]int, 0, len(res))
	for _, r := range res {
		i := base[r.Index]
		out = append(out, i)
		matches[i] = r.MatchedIndexes
	}
	return out
}

// highlightMatches renders s with the given byte offsets emphasized.
func highlightMatches(s string, idx []int, base, hi func(string) string) string {
	if len(idx) == 0 {
		return base(s)
	}
	set := make(map[int]bool, len(idx))
	for _, i := range idx {
		set[i] = true
	}
	var b strings.Builder
	var run strings.Builder
	runHi := false
	flush := func() {
		if run.Len() == 0 {
			return
		}
		if runHi {
			b.WriteString(hi(run.String()))
		} else {
			b.WriteString(base(run.String()))
		}
		run.Reset()
	}
	for i, r := range s {
		h := set[i]
		if h != runHi {
			flush()
			runHi = h
		}
		run.WriteRune(r)
	}
	flush()
	return b.String()
}

func parseUnix(s string) time.Time {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return time.Time{}
	}
	return time.Unix(n, 0)
}

func sortHist(h []histItem) {
	sort.SliceStable(h, func(i, j int) bool { return h[i].when.After(h[j].when) })
}

func ago(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	case d < 30*24*time.Hour:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	default:
		return t.Format("Jan 06")
	}
}

func openURL(url string) error {
	name := "xdg-open"
	if runtime.GOOS == "darwin" {
		name = "open"
	}
	return exec.Command(name, url).Start()
}
