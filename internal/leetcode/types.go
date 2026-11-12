package leetcode

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Problem is one row of the problem set.
type Problem struct {
	ID         string   `json:"questionFrontendId"`
	QuestionID string   `json:"questionId"`
	Title      string   `json:"title"`
	Slug       string   `json:"titleSlug"`
	Difficulty string   `json:"difficulty"`
	PaidOnly   bool     `json:"isPaidOnly"`
	Status     string   `json:"status"` // "ac", "notac", or ""
	AcRate     float64  `json:"acRate"`
	Tags       []string `json:"tags"`
}

type Snippet struct {
	Lang     string `json:"lang"`
	LangSlug string `json:"langSlug"`
	Code     string `json:"code"`
}

// Question is the full problem detail.
type Question struct {
	QuestionID          string    `json:"questionId"`
	FrontendID          string    `json:"questionFrontendId"`
	Title               string    `json:"title"`
	Slug                string    `json:"titleSlug"`
	Content             string    `json:"content"`
	Difficulty          string    `json:"difficulty"`
	IsPaidOnly          bool      `json:"isPaidOnly"`
	ExampleTestcaseList []string  `json:"exampleTestcaseList"`
	SampleTestCase      string    `json:"sampleTestCase"`
	MetaData            string    `json:"metaData"`
	CodeSnippets        []Snippet `json:"codeSnippets"`
	TopicTags           []struct {
		Name string `json:"name"`
	} `json:"topicTags"`
	Hints []string `json:"hints"`
	Stats string   `json:"stats"`
}

// ParamNames returns the function parameter names from the question metadata
// so testcase lines can be labeled ("nums = [1,2]").
func (q *Question) ParamNames() []string {
	var md struct {
		Params []struct {
			Name string `json:"name"`
		} `json:"params"`
	}
	if json.Unmarshal([]byte(q.MetaData), &md) != nil {
		return nil
	}
	names := make([]string, len(md.Params))
	for i, p := range md.Params {
		names[i] = p.Name
	}
	return names
}

// ExampleTestcases returns the default testcase input (one value per line).
func (q *Question) ExampleTestcases() string {
	if len(q.ExampleTestcaseList) > 0 {
		return strings.Join(q.ExampleTestcaseList, "\n")
	}
	return q.SampleTestCase
}

func (q *Question) Snippet(langSlug string) (Snippet, bool) {
	for _, s := range q.CodeSnippets {
		if s.LangSlug == langSlug {
			return s, true
		}
	}
	return Snippet{}, false
}

func (q *Question) TagNames() []string {
	out := make([]string, len(q.TopicTags))
	for i, t := range q.TopicTags {
		out[i] = t.Name
	}
	return out
}

// StrList decodes a JSON string, list of strings, or null.
type StrList []string

func (s *StrList) UnmarshalJSON(b []byte) error {
	switch {
	case len(b) == 0 || string(b) == "null":
		*s = nil
		return nil
	case b[0] == '"':
		var v string
		if err := json.Unmarshal(b, &v); err != nil {
			return err
		}
		*s = StrList{v}
		return nil
	default:
		var v []string
		if err := json.Unmarshal(b, &v); err != nil {
			return err
		}
		*s = v
		return nil
	}
}

func (s StrList) Joined() string { return strings.Join(s, "\n") }

// CheckResult is the judged result from /submissions/detail/<id>/check/ for
// both "run code" (interpret) and submissions.
type CheckResult struct {
	State             string   `json:"state"`
	StatusCode        int      `json:"status_code"`
	StatusMsg         string   `json:"status_msg"`
	RunSuccess        bool     `json:"run_success"`
	Lang              string   `json:"lang"`
	PrettyLang        string   `json:"pretty_lang"`
	StatusRuntime     string   `json:"status_runtime"`
	StatusMemory      string   `json:"status_memory"`
	RuntimePercentile *float64 `json:"runtime_percentile"`
	MemoryPercentile  *float64 `json:"memory_percentile"`
	CompileError      string   `json:"compile_error"`
	FullCompileError  string   `json:"full_compile_error"`
	RuntimeError      string   `json:"runtime_error"`
	FullRuntimeError  string   `json:"full_runtime_error"`
	CodeAnswer        StrList  `json:"code_answer"`
	ExpectedAnswer    StrList  `json:"expected_code_answer"`
	CodeOutput        StrList  `json:"code_output"`
	StdOutputList     StrList  `json:"std_output_list"`
	StdOutput         StrList  `json:"std_output"`
	CorrectAnswer     bool     `json:"correct_answer"`
	CompareResult     string   `json:"compare_result"`
	TotalCorrect      *int     `json:"total_correct"`
	TotalTestcases    *int     `json:"total_testcases"`
	LastTestcase      string   `json:"last_testcase"`
	ExpectedOutput    string   `json:"expected_output"`
	InputFormatted    string   `json:"input_formatted"`
	SubmissionID      string   `json:"submission_id"`
}

// Accepted reports whether the run/submission fully passed.
func (r *CheckResult) Accepted() bool {
	if r.StatusCode != 10 {
		return false
	}
	if r.TotalCorrect != nil && r.TotalTestcases != nil {
		return *r.TotalCorrect == *r.TotalTestcases
	}
	return r.CorrectAnswer || !strings.Contains(r.CompareResult, "0")
}

// Title is a human status line, e.g. "Wrong Answer".
func (r *CheckResult) Title() string {
	if r.StatusCode == 10 && !r.Accepted() {
		return "Wrong Answer"
	}
	if r.StatusMsg != "" {
		return r.StatusMsg
	}
	return StatusName(r.StatusCode)
}

func StatusName(code int) string {
	switch code {
	case 10:
		return "Accepted"
	case 11:
		return "Wrong Answer"
	case 12:
		return "Memory Limit Exceeded"
	case 13:
		return "Output Limit Exceeded"
	case 14:
		return "Time Limit Exceeded"
	case 15:
		return "Runtime Error"
	case 16:
		return "Internal Error"
	case 20:
		return "Compile Error"
	case 30:
		return "Timeout"
	default:
		return fmt.Sprintf("Status %d", code)
	}
}

type UserStatus struct {
	IsSignedIn bool   `json:"isSignedIn"`
	IsPremium  bool   `json:"isPremium"`
	Username   string `json:"username"`
}

// Submission is a row from the remote submission list.
type Submission struct {
	ID            string `json:"id"`
	StatusDisplay string `json:"statusDisplay"`
	Lang          string `json:"lang"`
	LangName      string `json:"langName"`
	Runtime       string `json:"runtime"`
	Memory        string `json:"memory"`
	Timestamp     string `json:"timestamp"`
}

// SubmissionDetail is the full remote submission including code.
type SubmissionDetail struct {
	Code              string   `json:"code"`
	RuntimeDisplay    string   `json:"runtimeDisplay"`
	RuntimePercentile *float64 `json:"runtimePercentile"`
	MemoryDisplay     string   `json:"memoryDisplay"`
	MemoryPercentile  *float64 `json:"memoryPercentile"`
	StatusCode        int      `json:"statusCode"`
	Timestamp         int64    `json:"timestamp"`
	Lang              struct {
		Name        string `json:"name"`
		VerboseName string `json:"verboseName"`
	} `json:"lang"`
	TotalCorrect   *int   `json:"totalCorrect"`
	TotalTestcases *int   `json:"totalTestcases"`
	LastTestcase   string `json:"lastTestcase"`
	ExpectedOutput string `json:"expectedOutput"`
	CodeOutput     string `json:"codeOutput"`
	StdOutput      string `json:"stdOutput"`
	RuntimeError   string `json:"runtimeError"`
	CompileError   string `json:"compileError"`
}

// AsCheckResult converts a remote submission into the judged-result shape so
// the UI renders both the same way.
func (d *SubmissionDetail) AsCheckResult() *CheckResult {
	return &CheckResult{
		State:             "SUCCESS",
		StatusCode:        d.StatusCode,
		StatusMsg:         StatusName(d.StatusCode),
		Lang:              d.Lang.Name,
		PrettyLang:        d.Lang.VerboseName,
		StatusRuntime:     d.RuntimeDisplay,
		StatusMemory:      d.MemoryDisplay,
		RuntimePercentile: d.RuntimePercentile,
		MemoryPercentile:  d.MemoryPercentile,
		FullCompileError:  d.CompileError,
		FullRuntimeError:  d.RuntimeError,
		CodeOutput:        StrList{d.CodeOutput},
		StdOutput:         StrList{d.StdOutput},
		TotalCorrect:      d.TotalCorrect,
		TotalTestcases:    d.TotalTestcases,
		LastTestcase:      d.LastTestcase,
		ExpectedOutput:    d.ExpectedOutput,
	}
}
