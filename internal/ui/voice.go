package ui

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/jhaton/leetbub/internal/voice"
)

// The voice tutor is an optional PersonaPlex child process. PersonaPlex can't
// call tools, so everything it knows comes from the prompt built when the
// session starts; switching problems restarts it with a fresh prompt.

const voicePause = 2 * time.Second // a gap this long starts a new transcript entry

type voiceMsg struct {
	gen int
	ev  voice.Event
	ch  <-chan voice.Event
}

func waitVoice(gen int, ch <-chan voice.Event) tea.Cmd {
	return func() tea.Msg {
		ev, ok := <-ch
		if !ok {
			return nil
		}
		return voiceMsg{gen: gen, ev: ev, ch: ch}
	}
}

func (m *Model) toggleVoice() tea.Cmd {
	if m.voice != nil {
		m.stopVoice()
		return m.notify("info", "voice tutor stopped")
	}
	return m.startVoice()
}

func (m *Model) startVoice() tea.Cmd {
	argv := m.cfg.VoiceCommand()
	if len(argv) == 0 {
		return m.notify("warn", "voice tutor not set up: add a [voice] command to your config (<space>uC)")
	}
	if m.q == nil {
		return m.notify("warn", "open a problem first")
	}
	s, err := voice.Start(argv, m.cfg.Voice.Voice, m.voicePrompt())
	if err != nil {
		return m.notifyErr("voice tutor", err)
	}
	m.voiceGen++
	m.voice, m.voiceSlug, m.voiceState, m.voiceEntry = s, m.q.Slug, "loading", nil
	return tea.Batch(m.notify("info", "voice tutor loading… (use headphones)"), waitVoice(m.voiceGen, s.Events()), m.startSpin())
}

func (m *Model) stopVoice() {
	if m.voice != nil {
		m.voice.Stop()
	}
	m.voice, m.voiceState, m.voiceEntry = nil, "", nil
}

// restartVoice re-primes a running voice tutor for the open problem.
func (m *Model) restartVoice() tea.Cmd {
	if m.voice == nil || m.q == nil || m.voiceSlug == m.q.Slug {
		return nil
	}
	m.stopVoice()
	return m.startVoice()
}

func (m *Model) onVoice(msg voiceMsg) tea.Cmd {
	next := waitVoice(msg.gen, msg.ch)
	if msg.gen != m.voiceGen {
		return next // drain a stopped session
	}
	switch msg.ev.Kind {
	case voice.EventReady:
		m.voiceState = "live"
		return tea.Batch(next, m.notify("ok", "voice tutor live — just talk"))
	case voice.EventText:
		c := m.chatFor(m.voiceSlug)
		text := msg.ev.Text
		if m.voiceEntry == nil || time.Since(m.voiceLast) > voicePause {
			m.voiceEntry = &chatEntry{role: "voice"}
			c.entries = append(c.entries, m.voiceEntry)
			text = strings.TrimLeft(text, " ")
		}
		m.voiceEntry.text += text
		m.voiceEntry.cacheLines = nil
		m.voiceLast = time.Now()
	case voice.EventExit:
		m.voice, m.voiceState, m.voiceEntry = nil, "", nil
		if msg.ev.Err != nil {
			return m.notifyErr("voice tutor", msg.ev.Err)
		}
		return nil
	}
	return next
}

var (
	reMDLink  = regexp.MustCompile(`!?\[([^\]]*)\]\([^)]*\)`)
	reMDMarks = regexp.MustCompile("[*_`#>|]+")
	reSpaces  = regexp.MustCompile(`\s+`)
)

// problemSummary returns the problem statement before the examples as plain
// text, cut at a sentence boundary near limit characters.
func problemSummary(md string, limit int) string {
	if i := strings.Index(md, "Example 1"); i >= 0 {
		md = md[:i]
	}
	md = reMDLink.ReplaceAllString(md, "$1")
	md = reMDMarks.ReplaceAllString(md, "")
	md = strings.TrimSpace(reSpaces.ReplaceAllString(md, " "))
	if len(md) <= limit {
		return md
	}
	cut := md[:limit]
	if i := strings.LastIndex(cut, ". "); i > limit/2 {
		return cut[:i+1]
	}
	return cut + "…"
}

// voicePrompt follows the teacher format PersonaPlex was trained on.
func (m *Model) voicePrompt() string {
	q := m.q
	lang := m.lang
	if sn, ok := q.Snippet(m.lang); ok && sn.Lang != "" {
		lang = sn.Lang
	}
	var b strings.Builder
	fmt.Fprintf(&b, "You are a wise and friendly teacher helping a student solve the LeetCode problem %s: %s", q.Title, problemSummary(m.descMD, 600))
	fmt.Fprintf(&b, " The student is coding in %s.", lang)
	if r := m.shown; r != nil && r.Res != nil {
		fmt.Fprintf(&b, " Their latest attempt got %s.", r.Res.Title())
	}
	b.WriteString(" Give hints and ask guiding questions instead of giving the answer. Keep replies short.")
	return b.String()
}
