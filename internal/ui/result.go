package ui

import (
	"fmt"
	"image/color"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/jhaton/leetbub/internal/leetcode"
	"github.com/jhaton/leetbub/internal/store"
)

// resultView is what the Result tab displays: a local run/submit or a remote
// submission.
type resultView struct {
	Kind  string // "run", "submit", "remote"
	When  time.Time
	Lang  string
	Input string
	Res   *leetcode.CheckResult
	Err   string
}

func fromEntry(e store.Entry) *resultView {
	return &resultView{Kind: e.Kind, When: e.Time, Lang: e.Lang, Input: e.Input, Res: e.Result, Err: e.Error}
}

// splitCases groups testcase input lines into cases of nParams lines.
func splitCases(input string, nParams int) [][]string {
	lines := strings.Split(strings.TrimRight(input, "\n"), "\n")
	if nParams <= 0 {
		nParams = 1
	}
	var out [][]string
	for i := 0; i < len(lines); i += nParams {
		out = append(out, lines[i:min(len(lines), i+nParams)])
	}
	return out
}

func percentile(p *float64) string {
	if p == nil {
		return ""
	}
	return fmt.Sprintf(" (beats %.1f%%)", *p)
}

func indentBlock(s string, prefix string, w int) []string {
	var out []string
	for _, ln := range strings.Split(strings.TrimRight(s, "\n"), "\n") {
		for _, wl := range strings.Split(ansi.Hardwrap(ln, max(10, w-len(prefix)), true), "\n") {
			out = append(out, prefix+wl)
		}
	}
	return out
}

// resultLines renders a result for the Result tab.
func resultLines(rv *resultView, params []string, w int) []string {
	if rv == nil {
		return []string{"", sDim.Render("  No results yet."), "", sDim.Render("  <space>r run against testcases"), sDim.Render("  <space>s submit")}
	}
	var out []string
	add := func(s ...string) { out = append(out, s...) }
	label := map[string]string{"run": "Run", "submit": "Submit", "remote": "Submission"}[rv.Kind]
	meta := sDim.Render(fmt.Sprintf("%s · %s · %s", label, rv.Lang, rv.When.Local().Format("Jan 2 15:04")))
	if rv.Err != "" {
		add(sRed.Bold(true).Render("✗ Error")+"  "+meta, "")
		add(indentBlock(rv.Err, "  ", w)...)
		return out
	}
	r := rv.Res
	if r == nil {
		return []string{meta}
	}
	title := r.Title()
	if r.Accepted() {
		title = sGreen.Bold(true).Render("✓ " + title)
	} else {
		title = sRed.Bold(true).Render("✗ " + title)
	}
	add(title + "  " + meta)

	if r.TotalCorrect != nil && r.TotalTestcases != nil {
		add(sFg.Render(fmt.Sprintf("  %d / %d testcases passed", *r.TotalCorrect, *r.TotalTestcases)))
	}
	if r.StatusRuntime != "" && r.StatusCode == 10 {
		add(sDim.Render("  Runtime ") + sCyan.Render(r.StatusRuntime+percentile(r.RuntimePercentile)))
	}
	if r.StatusMemory != "" && r.StatusCode == 10 {
		add(sDim.Render("  Memory  ") + sCyan.Render(r.StatusMemory+percentile(r.MemoryPercentile)))
	}

	if msg := firstNonEmpty(r.FullCompileError, r.CompileError); msg != "" {
		add("", sRed.Render("  Compile error"))
		add(indentBlock(msg, "    ", w)...)
	}
	if msg := firstNonEmpty(r.FullRuntimeError, r.RuntimeError); msg != "" {
		add("", sRed.Render("  Runtime error"))
		add(indentBlock(msg, "    ", w)...)
	}

	if rv.Kind == "run" && rv.Input != "" {
		cases := splitCases(rv.Input, len(params))
		for i, c := range cases {
			ok := i < len(r.CompareResult) && r.CompareResult[i] == '1'
			mark := sRed.Render("✗")
			if ok {
				mark = sGreen.Render("✓")
			}
			add("", mark+sBold.Render(fmt.Sprintf(" Case %d", i+1)))
			var tbl []string
			if len(c) == 1 {
				tbl = sqlTables(c[0], w-4, cGutter)
			}
			if tbl != nil {
				add(sDim.Render("    Input"))
				add(prefixLines(tbl, "    ")...)
			} else {
				for j, v := range c {
					name := fmt.Sprintf("arg%d", j+1)
					if j < len(params) {
						name = params[j]
					}
					add(indentBlock(sDim.Render(name+" = ")+v, "    ", w)...)
				}
			}
			if i < len(r.CodeAnswer) {
				border, style := cRed, sRed
				if ok {
					border, style = cGreen, sGreen
				}
				add(valueLines("Output   ", r.CodeAnswer[i], w, "    ", border, style)...)
			}
			if i < len(r.ExpectedAnswer) {
				add(valueLines("Expected ", r.ExpectedAnswer[i], w, "    ", cGutter, sFg)...)
			}
			if i < len(r.StdOutputList) && strings.TrimSpace(r.StdOutputList[i]) != "" {
				add(sDim.Render("    Stdout"))
				add(indentBlock(r.StdOutputList[i], "      ", w)...)
			}
		}
		return out
	}

	// Submissions: show the failing case.
	if r.LastTestcase != "" && !r.Accepted() {
		add("", sBold.Render("  Last testcase"))
		add(blockLines(r.LastTestcase, w, "    ", cGutter, sFg)...)
		if out := r.CodeOutput.Joined(); out != "" {
			add(sDim.Render("  Output"))
			add(blockLines(out, w, "    ", cRed, sRed)...)
		}
		if r.ExpectedOutput != "" {
			add(sDim.Render("  Expected"))
			add(blockLines(r.ExpectedOutput, w, "    ", cGutter, sFg)...)
		}
		if so := r.StdOutput.Joined(); strings.TrimSpace(so) != "" {
			add(sDim.Render("  Stdout"))
			add(indentBlock(so, "    ", w)...)
		}
	}
	return out
}

// valueLines renders "label value", or the label above a table when the
// value is LeetCode database JSON.
func valueLines(label, v string, w int, prefix string, border color.Color, style lipgloss.Style) []string {
	if tbl := sqlTables(v, w-len(prefix), border); tbl != nil {
		return append([]string{prefix + sDim.Render(strings.TrimSpace(label))}, prefixLines(tbl, prefix)...)
	}
	return indentBlock(sDim.Render(label)+style.Render(v), prefix, w)
}

// blockLines renders a value on its own lines (table when possible).
func blockLines(v string, w int, prefix string, border color.Color, style lipgloss.Style) []string {
	if tbl := sqlTables(v, w-len(prefix), border); tbl != nil {
		return prefixLines(tbl, prefix)
	}
	return indentBlock(style.Render(v), prefix, w)
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

// resultPlain formats a result for the AI agent.
func resultPlain(rv *resultView, params []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s (%s) at %s\n", rv.Kind, rv.Lang, rv.When.Local().Format(time.RFC822))
	if rv.Err != "" {
		fmt.Fprintf(&b, "Request error: %s\n", rv.Err)
		return b.String()
	}
	r := rv.Res
	if r == nil {
		return b.String()
	}
	fmt.Fprintf(&b, "Verdict: %s\n", r.Title())
	if r.TotalCorrect != nil && r.TotalTestcases != nil {
		fmt.Fprintf(&b, "Passed %d/%d testcases\n", *r.TotalCorrect, *r.TotalTestcases)
	}
	if r.StatusCode == 10 && r.StatusRuntime != "" {
		fmt.Fprintf(&b, "Runtime %s%s, memory %s%s\n", r.StatusRuntime, percentile(r.RuntimePercentile), r.StatusMemory, percentile(r.MemoryPercentile))
	}
	if msg := firstNonEmpty(r.FullCompileError, r.CompileError); msg != "" {
		fmt.Fprintf(&b, "Compile error:\n%s\n", msg)
	}
	if msg := firstNonEmpty(r.FullRuntimeError, r.RuntimeError); msg != "" {
		fmt.Fprintf(&b, "Runtime error:\n%s\n", msg)
	}
	if rv.Kind == "run" && rv.Input != "" {
		for i, c := range splitCases(rv.Input, len(params)) {
			ok := i < len(r.CompareResult) && r.CompareResult[i] == '1'
			fmt.Fprintf(&b, "Case %d (%s): input %s", i+1, map[bool]string{true: "pass", false: "FAIL"}[ok], strings.Join(c, ", "))
			if i < len(r.CodeAnswer) {
				fmt.Fprintf(&b, "; output %s", r.CodeAnswer[i])
			}
			if i < len(r.ExpectedAnswer) {
				fmt.Fprintf(&b, "; expected %s", r.ExpectedAnswer[i])
			}
			if i < len(r.StdOutputList) && strings.TrimSpace(r.StdOutputList[i]) != "" {
				fmt.Fprintf(&b, "; stdout %q", r.StdOutputList[i])
			}
			b.WriteByte('\n')
		}
	} else if r.LastTestcase != "" && !r.Accepted() {
		fmt.Fprintf(&b, "Failing input: %s\nOutput: %s\nExpected: %s\n", strings.ReplaceAll(r.LastTestcase, "\n", ", "), r.CodeOutput.Joined(), r.ExpectedOutput)
	}
	return b.String()
}
