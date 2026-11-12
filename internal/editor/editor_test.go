package editor

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

func press(e *Editor, keys ...string) {
	for _, k := range keys {
		var msg tea.KeyPressMsg
		switch k {
		case "enter":
			msg = tea.KeyPressMsg{Code: tea.KeyEnter}
		case "backspace":
			msg = tea.KeyPressMsg{Code: tea.KeyBackspace}
		case "esc":
			msg = tea.KeyPressMsg{Code: tea.KeyEscape}
		default:
			r := []rune(k)
			msg = tea.KeyPressMsg{Code: r[0], Text: k}
		}
		e.HandleKey(msg)
	}
}

func typed(s string) []string {
	var out []string
	for _, r := range s {
		out = append(out, string(r))
	}
	return out
}

func TestAutoPairs(t *testing.T) {
	tests := []struct {
		name  string
		start string // buffer before typing; cursor at end via "A"
		keys  []string
		want  string
	}{
		{"brace pairs", "func f() ", typed("{"), "func f() {}"},
		{"typing closer steps over it", "", typed("f(x)"), "f(x)"},
		{"nested", "", typed("a([{"), "a([{}])"},
		{"enter splits block", "func f() ", append(typed("{"), "enter"), "func f() {\n    \n}"},
		{"backspace deletes empty pair", "x = ", append(typed("["), "backspace"), "x = "},
		{"quote pairs and steps over", "s = ", typed(`"hi"`), `s = "hi"`},
		{"apostrophe after word not paired", "# don", typed("'t"), "# don't"},
		{"no pair before word char", "", append(typed("ab"), "esc", "0", "i", "("), "(ab"},
		{"escaped quote not paired", `s = "a\`, typed(`"`), `s = "a\"`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			e := New()
			e.SetText(tc.start)
			press(e, "A")
			press(e, tc.keys...)
			if got := e.Text(); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}

	t.Run("disabled inserts verbatim", func(t *testing.T) {
		e := New()
		e.AutoPairs = false
		press(e, "i")
		press(e, typed("f(")...)
		if got := e.Text(); got != "f(" {
			t.Fatalf("got %q", got)
		}
	})
}
