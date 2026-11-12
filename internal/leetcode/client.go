// Package leetcode is a minimal client for leetcode.com's GraphQL and judge
// endpoints.
package leetcode

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	BaseURL   = "https://leetcode.com"
	userAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/141.0.0.0 Safari/537.36"
)

// ErrAuth means the request needs (valid) LeetCode cookies.
var ErrAuth = errors.New("not signed in to LeetCode (import cookies with <space>Li)")

type Client struct {
	http *http.Client

	mu      sync.RWMutex
	session string
	csrf    string
}

func New(session, csrf string) *Client {
	return &Client{http: &http.Client{Timeout: 30 * time.Second}, session: session, csrf: csrf}
}

func (c *Client) SetAuth(session, csrf string) {
	c.mu.Lock()
	c.session, c.csrf = session, csrf
	c.mu.Unlock()
}

func (c *Client) HasAuth() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.session != "" && c.csrf != ""
}

func (c *Client) do(ctx context.Context, method, path string, body any, referer string, out any) error {
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, BaseURL+path, rdr)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", BaseURL)
	req.Header.Set("Referer", BaseURL+referer)
	c.mu.RLock()
	if c.session != "" || c.csrf != "" {
		req.Header.Set("Cookie", fmt.Sprintf("LEETCODE_SESSION=%s; csrftoken=%s", c.session, c.csrf))
		req.Header.Set("X-Csrftoken", c.csrf)
	}
	c.mu.RUnlock()

	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	switch {
	// LeetCode answers 499 when the session cookie is invalid/expired.
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden || resp.StatusCode == 499:
		return ErrAuth
	case resp.StatusCode == http.StatusTooManyRequests:
		return errors.New("LeetCode rate limit hit; wait a few seconds and retry")
	case resp.StatusCode >= 300:
		return fmt.Errorf("leetcode %s %s: %s: %s", method, path, resp.Status, snippet(data))
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("decode %s: %w (%s)", path, err, snippet(data))
	}
	return nil
}

func snippet(b []byte) string {
	s := strings.TrimSpace(string(b))
	if len(s) > 200 {
		s = s[:200] + "…"
	}
	return s
}

func (c *Client) graphql(ctx context.Context, query string, vars map[string]any, referer string, out any) error {
	var resp struct {
		Data   json.RawMessage `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := c.do(ctx, http.MethodPost, "/graphql/", map[string]any{"query": query, "variables": vars}, referer, &resp); err != nil {
		return err
	}
	if len(resp.Errors) > 0 {
		return fmt.Errorf("leetcode graphql: %s", resp.Errors[0].Message)
	}
	return json.Unmarshal(resp.Data, out)
}

const problemsQuery = `query problemsetQuestionList($limit: Int, $skip: Int) {
  questionList(categorySlug: "", limit: $limit, skip: $skip, filters: {}) {
    totalNum
    data { questionFrontendId questionId title titleSlug difficulty isPaidOnly status acRate topicTags { name } }
  }
}`

// listPageSize is the server-side cap on questionList's limit.
const listPageSize = 100

// Problems fetches the full problem set, paging concurrently.
func (c *Client) Problems(ctx context.Context) ([]Problem, error) {
	first, total, err := c.problemsPage(ctx, 0)
	if err != nil {
		return nil, err
	}
	pages := (total + listPageSize - 1) / listPageSize
	results := make([][]Problem, max(1, pages))
	results[0] = first

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var (
		wg       sync.WaitGroup
		errOnce  sync.Once
		firstErr error
		sem      = make(chan struct{}, 6)
	)
	for i := 1; i < pages; i++ {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			page, _, err := c.problemsPage(ctx, i*listPageSize)
			if err != nil {
				errOnce.Do(func() { firstErr = err; cancel() })
				return
			}
			results[i] = page
		})
	}
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	probs := make([]Problem, 0, total)
	for _, r := range results {
		probs = append(probs, r...)
	}
	return probs, nil
}

func (c *Client) problemsPage(ctx context.Context, skip int) ([]Problem, int, error) {
	var out struct {
		QuestionList struct {
			TotalNum int `json:"totalNum"`
			Data     []struct {
				Problem
				TopicTags []struct {
					Name string `json:"name"`
				} `json:"topicTags"`
				Status *string `json:"status"`
			} `json:"data"`
		} `json:"questionList"`
	}
	if err := c.graphql(ctx, problemsQuery, map[string]any{"limit": listPageSize, "skip": skip}, "/problemset/", &out); err != nil {
		return nil, 0, err
	}
	probs := make([]Problem, 0, len(out.QuestionList.Data))
	for _, d := range out.QuestionList.Data {
		p := d.Problem
		if d.Status != nil {
			p.Status = *d.Status
		}
		for _, t := range d.TopicTags {
			p.Tags = append(p.Tags, t.Name)
		}
		probs = append(probs, p)
	}
	return probs, out.QuestionList.TotalNum, nil
}

const questionQuery = `query questionData($titleSlug: String!) {
  question(titleSlug: $titleSlug) {
    questionId questionFrontendId title titleSlug content difficulty isPaidOnly
    exampleTestcaseList sampleTestCase metaData stats hints
    codeSnippets { lang langSlug code }
    topicTags { name }
  }
}`

func (c *Client) Question(ctx context.Context, slug string) (*Question, error) {
	var out struct {
		Question *Question `json:"question"`
	}
	if err := c.graphql(ctx, questionQuery, map[string]any{"titleSlug": slug}, "/problems/"+slug+"/", &out); err != nil {
		return nil, err
	}
	if out.Question == nil {
		return nil, fmt.Errorf("problem %q not found", slug)
	}
	return out.Question, nil
}

func (c *Client) UserStatus(ctx context.Context) (UserStatus, error) {
	var out struct {
		UserStatus UserStatus `json:"userStatus"`
	}
	err := c.graphql(ctx, `query { userStatus { isSignedIn isPremium username } }`, nil, "/", &out)
	return out.UserStatus, err
}

const submissionsQuery = `query submissionList($questionSlug: String!) {
  questionSubmissionList(offset: 0, limit: 20, questionSlug: $questionSlug) {
    submissions { id statusDisplay lang langName runtime memory timestamp }
  }
}`

func (c *Client) Submissions(ctx context.Context, slug string) ([]Submission, error) {
	if !c.HasAuth() {
		return nil, ErrAuth
	}
	var out struct {
		List *struct {
			Submissions []Submission `json:"submissions"`
		} `json:"questionSubmissionList"`
	}
	if err := c.graphql(ctx, submissionsQuery, map[string]any{"questionSlug": slug}, "/problems/"+slug+"/submissions/", &out); err != nil {
		return nil, err
	}
	if out.List == nil {
		return nil, ErrAuth
	}
	return out.List.Submissions, nil
}

const submissionDetailQuery = `query submissionDetails($submissionId: Int!) {
  submissionDetails(submissionId: $submissionId) {
    code runtimeDisplay runtimePercentile memoryDisplay memoryPercentile timestamp statusCode
    lang { name verboseName }
    totalCorrect totalTestcases lastTestcase expectedOutput codeOutput stdOutput runtimeError compileError
  }
}`

func (c *Client) SubmissionDetail(ctx context.Context, id string) (*SubmissionDetail, error) {
	n, err := strconv.Atoi(id)
	if err != nil {
		return nil, fmt.Errorf("bad submission id %q", id)
	}
	var out struct {
		Detail *SubmissionDetail `json:"submissionDetails"`
	}
	if err := c.graphql(ctx, submissionDetailQuery, map[string]any{"submissionId": n}, "/submissions/detail/"+id+"/", &out); err != nil {
		return nil, err
	}
	if out.Detail == nil {
		return nil, ErrAuth
	}
	return out.Detail, nil
}

// Run executes code against custom input ("Run" button) and waits for the result.
func (c *Client) Run(ctx context.Context, q *Question, lang, code, input string) (*CheckResult, error) {
	if !c.HasAuth() {
		return nil, ErrAuth
	}
	var resp struct {
		InterpretID string `json:"interpret_id"`
		Error       string `json:"error"`
	}
	body := map[string]any{"lang": lang, "question_id": q.QuestionID, "typed_code": code, "data_input": input}
	if err := c.do(ctx, http.MethodPost, "/problems/"+q.Slug+"/interpret_solution/", body, "/problems/"+q.Slug+"/", &resp); err != nil {
		return nil, err
	}
	if resp.InterpretID == "" {
		return nil, fmt.Errorf("run rejected: %s", orDefault(resp.Error, "no interpret id returned"))
	}
	return c.poll(ctx, resp.InterpretID, q.Slug)
}

// Submit submits code for judging and waits for the verdict.
func (c *Client) Submit(ctx context.Context, q *Question, lang, code string) (*CheckResult, error) {
	if !c.HasAuth() {
		return nil, ErrAuth
	}
	var resp struct {
		SubmissionID json.Number `json:"submission_id"`
		Error        string      `json:"error"`
	}
	body := map[string]any{"lang": lang, "question_id": q.QuestionID, "typed_code": code}
	if err := c.do(ctx, http.MethodPost, "/problems/"+q.Slug+"/submit/", body, "/problems/"+q.Slug+"/", &resp); err != nil {
		return nil, err
	}
	if resp.SubmissionID == "" {
		return nil, fmt.Errorf("submit rejected: %s", orDefault(resp.Error, "no submission id returned"))
	}
	res, err := c.poll(ctx, resp.SubmissionID.String(), q.Slug)
	if res != nil && res.SubmissionID == "" {
		res.SubmissionID = resp.SubmissionID.String()
	}
	return res, err
}

func (c *Client) poll(ctx context.Context, id, slug string) (*CheckResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	delay := 700 * time.Millisecond
	for {
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("waiting for judge: %w", ctx.Err())
		case <-time.After(delay):
		}
		var res CheckResult
		if err := c.do(ctx, http.MethodGet, "/submissions/detail/"+id+"/check/", nil, "/problems/"+slug+"/", &res); err != nil {
			return nil, err
		}
		if res.State == "SUCCESS" || res.State == "FAILURE" {
			return &res, nil
		}
		if delay < 2*time.Second {
			delay += 300 * time.Millisecond
		}
	}
}

func orDefault(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

// ProblemURL is the browser URL for a problem.
func ProblemURL(slug string) string { return BaseURL + "/problems/" + slug + "/" }
