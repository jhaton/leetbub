package ui

import (
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/jhaton/leetbub/internal/config"
	"github.com/jhaton/leetbub/internal/leetcode"
	"github.com/jhaton/leetbub/internal/store"
)

func newTestModel(t *testing.T) *Model {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir+"/cfg")
	t.Setenv("XDG_DATA_HOME", dir+"/data")
	t.Setenv("XDG_CACHE_HOME", dir+"/cache")
	paths := config.DefaultPaths()
	cfg, err := config.Load(paths)
	if err != nil {
		t.Fatal(err)
	}
	m := New(cfg, paths)
	m.Update(tea.WindowSizeMsg{Width: 200, Height: 50})
	q := &leetcode.Question{QuestionID: "1", FrontendID: "1", Title: "Two Sum", Slug: "two-sum",
		CodeSnippets: []leetcode.Snippet{{LangSlug: "python3", Code: "# py template\n"}, {LangSlug: "golang", Code: "// go template\n"}}}
	m.loadingQ = q.Slug
	m.Update(questionMsg{slug: q.Slug, q: q})
	return m
}

func TestOpenHistoryLoadsCodeAndKeepsUnsavedWork(t *testing.T) {
	m := newTestModel(t)
	for _, e := range []store.Entry{
		{Kind: "run", Time: time.Now().Add(-2 * time.Minute), Lang: "python3", Code: "# old attempt\n"},
		{Kind: "submit", Time: time.Now().Add(-time.Minute), Lang: "golang", Code: "// go submit\n", Result: &leetcode.CheckResult{StatusCode: 10}},
	} {
		h, err := m.st.PrependHistory("two-sum", e)
		if err != nil {
			t.Fatal(err)
		}
		m.localHist = h
	}
	m.rebuildHistory()
	m.code.ReplaceText("# work in progress\n")
	m.setFocus(paneHistory)

	// Second row is the python run; opening it replaces the editor contents.
	m.histCursor = 1
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if got := m.code.Text(); got != "# old attempt\n" || m.focus != paneHistory {
		t.Fatalf("code = %q, focus = %v", got, m.focus)
	}
	if m.hist[0].local == nil || m.hist[0].local.Kind != "draft" || m.hist[0].local.Code != "# work in progress\n" {
		t.Fatalf("unsaved work not kept as a draft: %+v", m.hist[0])
	}
	if m.hist[m.histCursor].local.Code != "# old attempt\n" {
		t.Fatal("cursor moved off the opened entry")
	}

	// Opening a Go entry switches language; the python attempt is already in
	// history, so no second draft is made.
	m.histCursor = 1
	for i, it := range m.hist {
		if it.local != nil && it.local.Lang == "golang" {
			m.histCursor = i
		}
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.lang != "golang" || m.code.Text() != "// go submit\n" {
		t.Fatalf("lang = %s, code = %q", m.lang, m.code.Text())
	}
	drafts := 0
	for _, e := range m.localHist {
		if e.Kind == "draft" {
			drafts++
		}
	}
	if drafts != 1 {
		t.Fatalf("drafts = %d, want 1", drafts)
	}
}

func TestStaleSubmissionResponseIgnored(t *testing.T) {
	m := newTestModel(t)
	before := m.code.Text()
	m.histReq = "2"
	m.Update(submissionCodeMsg{id: "1", slug: "two-sum", detail: &leetcode.SubmissionDetail{Code: "stale"}})
	if m.code.Text() != before {
		t.Fatalf("stale response replaced code: %q", m.code.Text())
	}
}
