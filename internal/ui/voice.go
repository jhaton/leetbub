package ui

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/jhaton/leetbub/internal/voice"
)

// The voice tutor is an optional PersonaPlex child process using the stock
// teacher prompt PersonaPlex ships with; longer, problem-specific prompts
// confused it. It's audio only: the model's text output is not shown.
const voicePrompt = "You are a wise and friendly teacher. Answer questions or provide advice in a clear and engaging way."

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
	return m.startVoice(m.cfg.Voice.Voice)
}

// startVoice (re)starts the tutor with a preset name or "random". The current
// session is only replaced once the new voice is known to be valid.
func (m *Model) startVoice(name string) tea.Cmd {
	argv := m.cfg.VoiceCommand()
	if len(argv) == 0 {
		return m.notify("warn", "voice tutor not set up: add a [voice] command to your config (<space>uC)")
	}
	name = voice.Resolve(name)
	if !slices.Contains(voice.Voices, name) {
		return m.notify("error", fmt.Sprintf("unknown voice %q (try <space>vp)", name))
	}
	m.stopVoice()
	s, err := voice.Start(argv, name, voicePrompt)
	if err != nil {
		return m.notifyErr("voice tutor", err)
	}
	m.voiceGen++
	m.voice, m.voiceState, m.voiceName = s, "loading", name
	return tea.Batch(m.notify("info", "voice tutor loading "+name+"… (use headphones)"), waitVoice(m.voiceGen, s.Events()), m.startSpin())
}

// pickVoice lets you audition presets: choosing one (re)starts the tutor
// with that voice.
func (m *Model) pickVoice() tea.Cmd {
	items := []pickItem{{label: "Random", value: "random", hint: sDim.Render("a different preset each start")}}
	for _, v := range voice.Voices {
		kind := "natural"
		if strings.HasPrefix(v, "VAR") {
			kind = "variety"
		}
		if v[3] == 'F' {
			kind += " · female"
		} else {
			kind += " · male"
		}
		hint := sDim.Render(kind)
		if v == m.voiceName && m.voice != nil {
			hint = sRed.Render("◉ ") + hint
		}
		items = append(items, pickItem{label: v, value: v, hint: hint})
	}
	m.overlay = newPicker("Voice", items, "", func(m *Model, it pickItem) tea.Cmd { return m.startVoice(it.value) })
	return nil
}

// stopVoice asks the session to exit and keeps it in voiceRetired so quit can
// wait for any that are still shutting down.
func (m *Model) stopVoice() {
	if m.voice != nil {
		m.voice.Stop()
		m.voiceRetired = append(m.voiceRetired, m.voice)
	}
	m.voice, m.voiceState = nil, ""
	live := m.voiceRetired[:0]
	for _, s := range m.voiceRetired {
		if !s.Exited() {
			live = append(live, s)
		}
	}
	m.voiceRetired = live
}

// closeVoice stops every session and waits briefly so none outlive leetbub.
func (m *Model) closeVoice() {
	m.stopVoice()
	for _, s := range m.voiceRetired {
		s.Close()
	}
	m.voiceRetired = nil
}

func (m *Model) onVoice(msg voiceMsg) tea.Cmd {
	next := waitVoice(msg.gen, msg.ch)
	if msg.gen != m.voiceGen {
		return next // drain a stopped session
	}
	switch msg.ev.Kind {
	case voice.EventReady:
		m.voiceState = "live"
		return tea.Batch(next, m.notify("ok", fmt.Sprintf("voice tutor live as %s — to keep it, set voice = %q under [voice]", m.voiceName, m.voiceName)))
	case voice.EventExit:
		m.voice, m.voiceState = nil, ""
		if msg.ev.Err != nil {
			return m.notifyErr("voice tutor", msg.ev.Err)
		}
		return nil
	}
	return next
}
