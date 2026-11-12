// Package ai implements a tool-using LeetCode tutor on top of OpenRouter's
// OpenAI-compatible chat completions API.
package ai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
)

type Message struct {
	Role       string     `json:"role"`
	Content    string     `json:"content"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
}

type ToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

// Context is a snapshot of editor state the tools read from. It is captured
// when the user sends a message so the agent goroutine never touches UI state.
type Context struct {
	ProblemTitle string
	ProblemID    string
	Difficulty   string
	Tags         []string
	Description  string // markdown
	Language     string
	Code         string
	Testcases    string
	Results      []string // formatted, newest first
	Hints        []string
}

type EventKind int

const (
	EventDelta EventKind = iota
	EventTool
	EventDone
	EventError
)

type Event struct {
	Kind EventKind
	Text string
	// Messages is the full API conversation after a successful turn (EventDone).
	Messages []Message
	Err      error
}

type Client struct {
	APIKey  string
	Model   string
	BaseURL string
	http    *http.Client
}

func NewClient(apiKey, model, baseURL string) *Client {
	return &Client{APIKey: apiKey, Model: model, BaseURL: strings.TrimRight(baseURL, "/"), http: &http.Client{}}
}

const systemPrompt = `You are a LeetCode tutor inside a terminal coding app. The student is solving a problem in their editor.

Teaching rules:
- Default to guidance, not answers: ask a leading question, give the next small hint, name the relevant pattern or data structure, or point at the specific line/edge case that is wrong.
- Escalate gradually. Only give a complete solution or rewrite their code when they explicitly ask for it (e.g. "show me the solution", "write it for me").
- When you do show code, use one fenced block tagged with their language, containing the full replacement file so it can be applied to the editor directly. Snippets that are not meant to replace the file should be short and clearly partial.
- Use the tools to look at the problem, their current code, testcases, and latest run/submit results before answering questions about them. Do not guess at their code.
- Be concise; the chat pane is small. Prefer short paragraphs and bullet lists. Use markdown.`

var tools = []map[string]any{
	tool("get_problem", "Get the problem statement (markdown), difficulty, tags, and example testcases.", nil),
	tool("get_code", "Get the student's current editor code (with line numbers) and language.", nil),
	tool("get_testcases", "Get the custom testcase input used for Run.", nil),
	tool("get_results", "Get the latest run/submit results: verdicts, inputs, outputs, expected outputs, errors.", map[string]any{
		"limit": map[string]any{"type": "integer", "description": "How many recent results to return (default 3)."},
	}),
	tool("get_official_hints", "Get LeetCode's official hints for this problem, in order. Reveal them to the student one at a time.", nil),
}

func tool(name, desc string, props map[string]any) map[string]any {
	if props == nil {
		props = map[string]any{}
	}
	return map[string]any{
		"type": "function",
		"function": map[string]any{
			"name":        name,
			"description": desc,
			"parameters":  map[string]any{"type": "object", "properties": props},
		},
	}
}

func (c *Context) call(name, args string) string {
	switch name {
	case "get_problem":
		if c.ProblemTitle == "" {
			return "No problem is open."
		}
		return fmt.Sprintf("# %s. %s\nDifficulty: %s\nTags: %s\n\n%s\n\nExample testcase input:\n%s",
			c.ProblemID, c.ProblemTitle, c.Difficulty, strings.Join(c.Tags, ", "), c.Description, c.Testcases)
	case "get_code":
		if strings.TrimSpace(c.Code) == "" {
			return "The editor is empty."
		}
		var b strings.Builder
		fmt.Fprintf(&b, "Language: %s\n", c.Language)
		for i, ln := range strings.Split(c.Code, "\n") {
			fmt.Fprintf(&b, "%4d | %s\n", i+1, ln)
		}
		return b.String()
	case "get_testcases":
		return orNone(c.Testcases, "No testcases.")
	case "get_results":
		var a struct {
			Limit int `json:"limit"`
		}
		_ = json.Unmarshal([]byte(args), &a)
		if a.Limit <= 0 {
			a.Limit = 3
		}
		if len(c.Results) == 0 {
			return "The student has not run or submitted this problem yet."
		}
		n := min(a.Limit, len(c.Results))
		return strings.Join(c.Results[:n], "\n\n---\n\n")
	case "get_official_hints":
		if len(c.Hints) == 0 {
			return "This problem has no official hints."
		}
		var b strings.Builder
		for i, h := range c.Hints {
			fmt.Fprintf(&b, "Hint %d: %s\n", i+1, h)
		}
		return b.String()
	}
	return "unknown tool " + name
}

func orNone(s, d string) string {
	if strings.TrimSpace(s) == "" {
		return d
	}
	return s
}

func toolLabel(name string) string {
	switch name {
	case "get_problem":
		return "reading problem"
	case "get_code":
		return "reading your code"
	case "get_testcases":
		return "reading testcases"
	case "get_results":
		return "reading results"
	case "get_official_hints":
		return "checking official hints"
	}
	return name
}

// Run executes one user turn: it streams the reply, executing tool calls
// until the model answers, and sends events on out. out is closed on return.
func (c *Client) Run(ctx context.Context, history []Message, snap Context, out chan<- Event) {
	defer close(out)
	if c.APIKey == "" {
		out <- Event{Kind: EventError, Err: errors.New("no OpenRouter API key: set OPENROUTER_API_KEY or [ai] api_key in config.toml")}
		return
	}
	sys := systemPrompt
	if snap.ProblemTitle != "" {
		sys += fmt.Sprintf("\n\nCurrent problem: %s. %s (%s). Student's language: %s.", snap.ProblemID, snap.ProblemTitle, snap.Difficulty, snap.Language)
	}
	msgs := append([]Message(nil), history...)
	for range 10 {
		reply, err := c.stream(ctx, append([]Message{{Role: "system", Content: sys}}, msgs...), out)
		if err != nil {
			out <- Event{Kind: EventError, Err: err}
			return
		}
		msgs = append(msgs, reply)
		if len(reply.ToolCalls) == 0 {
			out <- Event{Kind: EventDone, Messages: msgs}
			return
		}
		for _, tc := range reply.ToolCalls {
			out <- Event{Kind: EventTool, Text: toolLabel(tc.Function.Name)}
			msgs = append(msgs, Message{Role: "tool", ToolCallID: tc.ID, Content: snap.call(tc.Function.Name, tc.Function.Arguments)})
		}
	}
	out <- Event{Kind: EventError, Err: errors.New("agent stopped after too many tool calls")}
}

type streamChunk struct {
	Choices []struct {
		Delta struct {
			Content   string `json:"content"`
			ToolCalls []struct {
				Index    int    `json:"index"`
				ID       string `json:"id"`
				Type     string `json:"type"`
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"delta"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func (c *Client) stream(ctx context.Context, msgs []Message, out chan<- Event) (Message, error) {
	body, err := json.Marshal(map[string]any{
		"model":    c.Model,
		"messages": msgs,
		"tools":    tools,
		"stream":   true,
	})
	if err != nil {
		return Message{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return Message{}, err
	}
	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("HTTP-Referer", "https://github.com/jhaton/leetbub")
	req.Header.Set("X-Title", "leetbub")
	resp, err := c.http.Do(req)
	if err != nil {
		return Message{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		var e struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(b, &e) == nil && e.Error.Message != "" {
			return Message{}, fmt.Errorf("openrouter: %s", e.Error.Message)
		}
		return Message{}, fmt.Errorf("openrouter: %s: %s", resp.Status, strings.TrimSpace(string(b)))
	}

	reply := Message{Role: "assistant"}
	var content strings.Builder
	calls := map[int]*ToolCall{}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "data:") {
			continue // SSE comments / keep-alives
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			break
		}
		var ch streamChunk
		if json.Unmarshal([]byte(data), &ch) != nil {
			continue
		}
		if ch.Error != nil {
			return Message{}, fmt.Errorf("openrouter: %s", ch.Error.Message)
		}
		for _, choice := range ch.Choices {
			if d := choice.Delta.Content; d != "" {
				content.WriteString(d)
				out <- Event{Kind: EventDelta, Text: d}
			}
			for _, tc := range choice.Delta.ToolCalls {
				call, ok := calls[tc.Index]
				if !ok {
					call = &ToolCall{Type: "function"}
					calls[tc.Index] = call
				}
				if tc.ID != "" {
					call.ID = tc.ID
				}
				if tc.Function.Name != "" {
					call.Function.Name += tc.Function.Name
				}
				call.Function.Arguments += tc.Function.Arguments
			}
		}
	}
	if err := sc.Err(); err != nil {
		return Message{}, err
	}
	reply.Content = content.String()
	idx := make([]int, 0, len(calls))
	for i := range calls {
		idx = append(idx, i)
	}
	sort.Ints(idx)
	for _, i := range idx {
		call := calls[i]
		if call.ID == "" {
			call.ID = fmt.Sprintf("call_%d", i)
		}
		if call.Function.Arguments == "" {
			call.Function.Arguments = "{}"
		}
		reply.ToolCalls = append(reply.ToolCalls, *call)
	}
	return reply, nil
}

// LastCodeBlock returns the last fenced code block in markdown text.
func LastCodeBlock(md string) (string, bool) {
	lines := strings.Split(md, "\n")
	var cur []string
	var last []string
	in, found := false, false
	for _, ln := range lines {
		t := strings.TrimSpace(ln)
		if strings.HasPrefix(t, "```") {
			if in {
				last, found = cur, true
				cur, in = nil, false
			} else {
				in = true
				cur = nil
			}
			continue
		}
		if in {
			cur = append(cur, ln)
		}
	}
	if !found {
		return "", false
	}
	return strings.Join(last, "\n") + "\n", true
}
