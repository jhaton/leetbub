package ui

import (
	"errors"
	"fmt"
	"strconv"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/jhaton/leetbub/internal/leetcode"
)

// activeList narrows the Problems pane to a list, in the list's order.
type activeList struct {
	name    string
	slugs   []string
	section map[string]string // slug -> study plan section name
}

type (
	listsMsg struct {
		plans, mine       []leetcode.ProblemList
		plansErr, mineErr error
	}
	listDetailMsg struct {
		list   leetcode.ProblemList
		detail *leetcode.ListDetail
		err    error
	}
)

func (m *Model) openListPicker(initial string) tea.Cmd {
	if m.plans == nil {
		m.listPickerPending, m.listPickerQuery = true, initial
		return tea.Batch(m.notify("info", "loading problem lists…"), m.fetchLists())
	}
	m.showListPicker(initial)
	return nil
}

func (m *Model) fetchLists() tea.Cmd {
	lc := m.lc
	return func() tea.Msg {
		ctx, cancel := timeout(30 * time.Second)
		defer cancel()
		var msg listsMsg
		msg.plans, msg.plansErr = lc.StudyPlans(ctx)
		if lc.HasAuth() {
			msg.mine, msg.mineErr = lc.MyLists(ctx)
		}
		return msg
	}
}

func (m *Model) onLists(msg listsMsg) tea.Cmd {
	m.listPickerPending = m.listPickerPending && msg.plansErr == nil
	if msg.plansErr != nil {
		return m.notifyErr("study plans", msg.plansErr)
	}
	m.plans, m.myLists = msg.plans, msg.mine
	var cmd tea.Cmd
	if msg.mineErr != nil && !errors.Is(msg.mineErr, leetcode.ErrAuth) {
		cmd = m.notifyErr("your lists", msg.mineErr)
	}
	if m.listPickerPending {
		m.listPickerPending = false
		m.showListPicker(m.listPickerQuery)
	}
	return cmd
}

func (m *Model) showListPicker(initial string) {
	lists := append(append([]leetcode.ProblemList(nil), m.myLists...), m.plans...)
	var items []pickItem
	if m.list != nil {
		items = append(items, pickItem{label: "All problems (clear list)", value: ""})
	}
	for i, l := range lists {
		kind := map[string]string{
			"mine":  sMagenta.Render("your list"),
			"saved": sCyan.Render("saved list"),
			"plan":  sBlue.Render("study plan"),
		}[l.Kind]
		if l.Premium {
			kind = sOrange.Render("$ ") + kind
		}
		items = append(items, pickItem{label: l.Name, hint: kind + sDim.Render(fmt.Sprintf(" %4d", l.Count)), value: strconv.Itoa(i)})
	}
	title := "Problem lists"
	if !m.lc.HasAuth() {
		title += " (sign in to see yours)"
	}
	m.overlay = newPicker(title, items, initial, func(m *Model, it pickItem) tea.Cmd {
		if it.value == "" {
			m.list = nil
			m.refilter()
			return m.notify("info", "showing all problems")
		}
		i, _ := strconv.Atoi(it.value)
		return m.selectList(lists[i])
	})
}

func (m *Model) selectList(l leetcode.ProblemList) tea.Cmd {
	if d, ok := m.listDetails[l.Slug]; ok {
		return m.applyList(d)
	}
	lc := m.lc
	return tea.Batch(m.notify("info", "loading "+l.Name+"…"), func() tea.Msg {
		ctx, cancel := timeout(30 * time.Second)
		defer cancel()
		d, err := lc.ListDetail(ctx, l)
		return listDetailMsg{list: l, detail: d, err: err}
	})
}

func (m *Model) onListDetail(msg listDetailMsg) tea.Cmd {
	if msg.err != nil {
		return m.notifyErr(msg.list.Name, msg.err)
	}
	m.listDetails[msg.list.Slug] = msg.detail
	return m.applyList(msg.detail)
}

func (m *Model) applyList(d *leetcode.ListDetail) tea.Cmd {
	al := &activeList{name: d.Name, section: map[string]string{}}
	for _, s := range d.Sections {
		for _, slug := range s.Slugs {
			al.slugs = append(al.slugs, slug)
			if s.Name != "" {
				al.section[slug] = s.Name
			}
		}
	}
	m.list = al
	m.query = ""
	m.probCursor, m.probOffset = 0, 0
	m.refilter()
	m.setFocus(paneProblems)
	return m.notify("info", fmt.Sprintf("%s: %d problems (esc shows all)", d.Name, len(m.filtered)))
}

// listOrder returns problem indices in the active list's order, or all
// problems when no list is active.
func (m *Model) listOrder() []int {
	if m.list == nil {
		out := make([]int, len(m.problems))
		for i := range out {
			out[i] = i
		}
		return out
	}
	out := make([]int, 0, len(m.list.slugs))
	for _, slug := range m.list.slugs {
		if i, ok := m.slugIdx[slug]; ok {
			out = append(out, i)
		}
	}
	return out
}

func (m *Model) setProblems(probs []leetcode.Problem) {
	m.problems = probs
	m.slugIdx = make(map[string]int, len(probs))
	for i, p := range probs {
		m.slugIdx[p.Slug] = i
	}
	m.refilter()
}
