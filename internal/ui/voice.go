package ui

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/jhaton/leetbub/internal/voice"
)

// The voice tutor is an optional PersonaPlex child process using the stock
// teacher prompt PersonaPlex ships with; longer, problem-specific prompts
// confused it.
const voicePrompt = "You are a wise and friendly teacher. Answer questions or provide advice in a clear and engaging way."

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
	s, err := voice.Start(argv, m.cfg.Voice.Voice, voicePrompt)
	if err != nil {
		return m.notifyErr("voice tutor", err)
	}
	m.voiceGen++
	m.voice, m.voiceState, m.voiceEntry = s, "loading", nil
	return tea.Batch(m.notify("info", "voice tutor loading… (use headphones)"), waitVoice(m.voiceGen, s.Events()), m.startSpin())
}

func (m *Model) stopVoice() {
	if m.voice != nil {
		m.voice.Stop()
	}
	m.voice, m.voiceState, m.voiceEntry = nil, "", nil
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
		// Transcript goes to the open problem's chat; a switch starts a new entry.
		slug := ""
		if m.q != nil {
			slug = m.q.Slug
		}
		text := msg.ev.Text
		if m.voiceEntry == nil || m.voiceSlug != slug || time.Since(m.voiceLast) > voicePause {
			m.voiceEntry, m.voiceSlug = &chatEntry{role: "voice"}, slug
			c := m.chatFor(slug)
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
