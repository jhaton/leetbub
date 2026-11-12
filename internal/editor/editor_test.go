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

func TestVisualMode(t *testing.T) {
	const buf = "def f(a, b):\n    return a + b\n# end"
	tests := []struct {
		name     string
		keys     []string
		wantText string // buffer after the keys
		wantClip string // system clipboard contents ("" = untouched)
		wantMode Mode
	}{
		{"v e y copies to word end", []string{"w", "v", "e", "y"}, buf, "f(", Normal},
		{"v across lines copies inclusive of cursor char", []string{"w", "w", "w", "v", "j", "y"}, buf, "a, b):\n    ret", Normal},
		{"V copies whole lines with trailing newline", []string{"V", "j", "y"}, buf, "def f(a, b):\n    return a + b\n", Normal},
		{"o swaps ends before copying", []string{"j", "$", "v", "b", "o", "h", "y"}, buf, "+ ", Normal},
		{"v d deletes across lines", []string{"w", "v", "j", "d"}, "def eturn a + b\n# end", "f(a, b):\n    r", Normal},
		{"V d deletes lines", []string{"j", "V", "j", "d"}, "def f(a, b):", "    return a + b\n# end\n", Normal},
		{"V c replaces lines and inserts", []string{"j", "V", "c"}, "def f(a, b):\n    \n# end", "    return a + b\n", Insert},
		{"V > indents selection", []string{"V", "j", ">"}, "    def f(a, b):\n        return a + b\n# end", "", Normal},
		{"esc cancels without copying", []string{"v", "$", "esc"}, buf, "", Normal},
		{"gg extends selection to top", []string{"G", "V", "g", "g", "y"}, buf, buf + "\n", Normal},
		{"yy in normal mode also copies", []string{"j", "y", "y"}, buf, "    return a + b\n", Normal},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			e := New()
			e.SetText(buf)
			press(e, tc.keys...)
			if got := e.Text(); got != tc.wantText {
				t.Errorf("text = %q, want %q", got, tc.wantText)
			}
			clip, ok := e.TakeClipboard()
			if tc.wantClip == "" && ok {
				t.Errorf("clipboard unexpectedly set to %q", clip)
			}
			if tc.wantClip != "" && clip != tc.wantClip {
				t.Errorf("clipboard = %q, want %q", clip, tc.wantClip)
			}
			if e.Mode() != tc.wantMode {
				t.Errorf("mode = %v, want %v", e.Mode(), tc.wantMode)
			}
		})
	}

	t.Run("charwise multi-line yank pastes back verbatim", func(t *testing.T) {
		e := New()
		e.SetText("ab\ncd")
		press(e, "l", "v", "j", "y", "G", "$", "p")
		if got := e.Text(); got != "ab\ncdb\ncd" {
			t.Fatalf("got %q", got)
		}
	})
}
