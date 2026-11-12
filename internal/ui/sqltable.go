package ui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image/color"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/table"
)

const maxTableRows = 20

// sqlTables renders LeetCode's database/pandas JSON as tables, or returns nil
// when s isn't table data. Two shapes exist:
//
//	input:  {"headers": {"Person": [cols]}, "rows": {"Person": [[...]]}}
//	result: {"headers": [cols], "values": [[...]]}
func sqlTables(s string, w int, border color.Color) []string {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "{") || !strings.Contains(s, `"headers"`) {
		return nil
	}
	var raw struct {
		Headers json.RawMessage `json:"headers"`
		Rows    json.RawMessage `json:"rows"`
		Values  json.RawMessage `json:"values"`
	}
	if json.Unmarshal([]byte(s), &raw) != nil {
		return nil
	}
	var cols []string
	if json.Unmarshal(raw.Headers, &cols) == nil {
		rowsRaw := raw.Values
		if len(rowsRaw) == 0 {
			rowsRaw = raw.Rows
		}
		rows, ok := decodeRows(rowsRaw)
		if !ok {
			return nil
		}
		return renderTable("", cols, rows, w, border)
	}
	var headers map[string][]string
	var rowsBy map[string]json.RawMessage
	if json.Unmarshal(raw.Headers, &headers) != nil || json.Unmarshal(raw.Rows, &rowsBy) != nil {
		return nil
	}
	var out []string
	for _, name := range objectKeys(raw.Headers) {
		rows, ok := decodeRows(rowsBy[name])
		if !ok {
			return nil
		}
		out = append(out, renderTable(name, headers[name], rows, w, border)...)
	}
	return out
}

// objectKeys returns a JSON object's keys in document order (tables are
// listed in schema order).
func objectKeys(raw json.RawMessage) []string {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil
	}
	var keys []string
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return keys
		}
		keys = append(keys, fmt.Sprint(tok))
		var skip json.RawMessage
		if dec.Decode(&skip) != nil {
			return keys
		}
	}
	return keys
}

func decodeRows(raw json.RawMessage) ([][]string, bool) {
	if len(raw) == 0 {
		return nil, true
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var rows [][]any
	if dec.Decode(&rows) != nil {
		return nil, false
	}
	out := make([][]string, len(rows))
	for i, r := range rows {
		out[i] = make([]string, len(r))
		for j, v := range r {
			out[i][j] = cellString(v)
		}
	}
	return out, true
}

func cellString(v any) string {
	switch v := v.(type) {
	case nil:
		return "null"
	case string:
		return v
	case json.Number:
		return v.String()
	case bool:
		return strconv.FormatBool(v)
	default:
		b, _ := json.Marshal(v)
		return string(b)
	}
}

func renderTable(name string, cols []string, rows [][]string, w int, border color.Color) []string {
	shown := rows[:min(len(rows), maxTableRows)]
	t := table.New().
		Border(lipgloss.RoundedBorder()).
		BorderStyle(lipgloss.NewStyle().Foreground(border)).
		Headers(cols...).
		Rows(shown...).
		StyleFunc(func(row, _ int) lipgloss.Style {
			if row == table.HeaderRow {
				return lipgloss.NewStyle().Foreground(cCyan).Bold(true).Padding(0, 1)
			}
			return lipgloss.NewStyle().Foreground(cFg).Padding(0, 1)
		})
	rendered := t.String()
	if lipgloss.Width(rendered) > w {
		rendered = t.Width(w).String()
	}
	var out []string
	if name != "" {
		out = append(out, sDim.Render(name))
	}
	out = append(out, strings.Split(rendered, "\n")...)
	if len(rows) > len(shown) {
		out = append(out, sDim.Render(fmt.Sprintf("… %d more rows", len(rows)-len(shown))))
	}
	return out
}

func prefixLines(lines []string, prefix string) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = prefix + l
	}
	return out
}
