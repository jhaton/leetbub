package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/jhaton/leetbub/internal/leetcode"
)

func TestListFilterKeepsListOrderAndCombines(t *testing.T) {
	m := newTestModel(t)
	m.setProblems([]leetcode.Problem{
		{ID: "1", Slug: "a", Title: "A", Difficulty: "Easy", Tags: []string{"Array"}},
		{ID: "2", Slug: "b", Title: "B", Difficulty: "Medium", Tags: []string{"Database"}},
		{ID: "3", Slug: "c", Title: "C", Difficulty: "Easy", Tags: []string{"Database"}},
	})
	m.applyList(&leetcode.ListDetail{Name: "Plan", Sections: []leetcode.ListSection{
		{Name: "Basics", Slugs: []string{"c", "missing-from-cache", "a"}},
		{Name: "More", Slugs: []string{"b"}},
	}})
	ids := func() string {
		var out []string
		for _, i := range m.filtered {
			out = append(out, m.problems[i].ID)
		}
		return strings.Join(out, ",")
	}
	if got := ids(); got != "3,1,2" {
		t.Fatalf("list order = %s, want 3,1,2", got)
	}
	if m.list.section["b"] != "More" {
		t.Fatalf("section = %q", m.list.section["b"])
	}
	m.cmdFilter("sql")
	if got := ids(); got != "3,2" {
		t.Fatalf("list + sql filter = %s, want 3,2", got)
	}
	m.clearFilters()
	if m.list != nil || ids() != "1,2,3" {
		t.Fatalf("clearFilters left list=%v ids=%s", m.list, ids())
	}
}

func TestSQLTables(t *testing.T) {
	input := `{"headers":{"Person":["id","name"],"Address":["city"]},"rows":{"Person":[[1,"Ann"]],"Address":[[null]]}}`
	lines := ansi.Strip(strings.Join(sqlTables(input, 80, cGutter), "\n"))
	if !strings.Contains(lines, "Person") || !strings.Contains(lines, "Ann") || !strings.Contains(lines, "null") {
		t.Fatalf("input tables:\n%s", lines)
	}
	if strings.Index(lines, "Person") > strings.Index(lines, "Address") {
		t.Fatalf("tables out of schema order:\n%s", lines)
	}
	result := `{"headers": ["total"], "values": [[1.50], [2]]}`
	if got := ansi.Strip(strings.Join(sqlTables(result, 80, cGutter), "\n")); !strings.Contains(got, "1.50") || !strings.Contains(got, "total") {
		t.Fatalf("result table (numbers must keep their text):\n%s", got)
	}
	for _, notTable := range []string{"[0,1]", `{"a":1}`, "9"} {
		if sqlTables(notTable, 80, cGutter) != nil {
			t.Errorf("%q rendered as a table", notTable)
		}
	}
}
