// Package store persists solutions, testcases, run history, caches and
// session state on disk.
package store

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/jhaton/leetbub/internal/leetcode"
)

type Store struct {
	SolutionsDir string
	DataDir      string
	CacheDir     string
}

func New(solutionsDir, dataDir, cacheDir string) *Store {
	return &Store{SolutionsDir: solutionsDir, DataDir: dataDir, CacheDir: cacheDir}
}

func readJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func writeJSON(path string, v any, perm fs.FileMode) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return writeFile(path, b, perm)
}

// writeFile writes atomically via a temp file + rename.
func writeFile(path string, b []byte, perm fs.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, perm); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// ---- solutions ----

func (s *Store) SolutionPath(id, slug, lang string) string {
	return filepath.Join(s.SolutionsDir, id+"."+slug+FileSuffix(lang))
}

func (s *Store) LoadSolution(id, slug, lang string) (string, bool) {
	b, err := os.ReadFile(s.SolutionPath(id, slug, lang))
	if err != nil {
		return "", false
	}
	return string(b), true
}

func (s *Store) SaveSolution(id, slug, lang, code string) error {
	return writeFile(s.SolutionPath(id, slug, lang), []byte(code), 0o644)
}

// ---- testcases ----

func (s *Store) testcasePath(slug string) string {
	return filepath.Join(s.DataDir, "testcases", slug+".txt")
}

func (s *Store) LoadTestcases(slug string) (string, bool) {
	b, err := os.ReadFile(s.testcasePath(slug))
	if err != nil {
		return "", false
	}
	return string(b), true
}

func (s *Store) SaveTestcases(slug, text string) error {
	return writeFile(s.testcasePath(slug), []byte(text), 0o644)
}

// ---- history ----

// Entry is one local run or submission result.
type Entry struct {
	Kind   string                `json:"kind"` // "run", "submit", or "draft" (code saved before a history load replaced it)
	Time   time.Time             `json:"time"`
	Lang   string                `json:"lang"`
	Code   string                `json:"code"`
	Input  string                `json:"input,omitempty"`
	Result *leetcode.CheckResult `json:"result,omitempty"`
	Error  string                `json:"error,omitempty"`
}

const maxHistory = 100

func (s *Store) historyPath(slug string) string {
	return filepath.Join(s.DataDir, "history", slug+".json")
}

// LoadHistory returns entries newest first.
func (s *Store) LoadHistory(slug string) []Entry {
	var out []Entry
	_ = readJSON(s.historyPath(slug), &out)
	return out
}

func (s *Store) PrependHistory(slug string, e Entry) ([]Entry, error) {
	h := append([]Entry{e}, s.LoadHistory(slug)...)
	if len(h) > maxHistory {
		h = h[:maxHistory]
	}
	return h, writeJSON(s.historyPath(slug), h, 0o644)
}

// ---- caches ----

type problemsCache struct {
	Fetched  time.Time          `json:"fetched"`
	Problems []leetcode.Problem `json:"problems"`
}

func (s *Store) LoadProblems() ([]leetcode.Problem, time.Time) {
	var c problemsCache
	if readJSON(filepath.Join(s.CacheDir, "problems.json"), &c) != nil {
		return nil, time.Time{}
	}
	return c.Problems, c.Fetched
}

func (s *Store) SaveProblems(p []leetcode.Problem, fetched time.Time) error {
	return writeJSON(filepath.Join(s.CacheDir, "problems.json"), problemsCache{Fetched: fetched, Problems: p}, 0o644)
}

func (s *Store) questionPath(slug string) string {
	return filepath.Join(s.CacheDir, "questions", slug+".json")
}

func (s *Store) LoadQuestion(slug string) (*leetcode.Question, bool) {
	var q leetcode.Question
	if readJSON(s.questionPath(slug), &q) != nil || q.Slug == "" {
		return nil, false
	}
	return &q, true
}

func (s *Store) SaveQuestion(q *leetcode.Question) error {
	return writeJSON(s.questionPath(q.Slug), q, 0o644)
}

// ---- auth ----

type Auth struct {
	Session    string    `json:"session"`
	CSRFToken  string    `json:"csrftoken"`
	Source     string    `json:"source"`
	ImportedAt time.Time `json:"imported_at"`
}

func (s *Store) authPath() string { return filepath.Join(s.DataDir, "auth.json") }

func (s *Store) LoadAuth() (Auth, bool) {
	var a Auth
	if readJSON(s.authPath(), &a) != nil || a.Session == "" {
		return Auth{}, false
	}
	return a, true
}

func (s *Store) SaveAuth(a Auth) error { return writeJSON(s.authPath(), a, 0o600) }

func (s *Store) ClearAuth() error {
	err := os.Remove(s.authPath())
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// ---- session state ----

type State struct {
	LastProblem string            `json:"last_problem"`
	ProblemLang map[string]string `json:"problem_lang"`
	HintsShown  map[string]int    `json:"hints_shown"`
}

func (s *Store) statePath() string { return filepath.Join(s.DataDir, "state.json") }

func (s *Store) LoadState() State {
	var st State
	_ = readJSON(s.statePath(), &st)
	if st.ProblemLang == nil {
		st.ProblemLang = map[string]string{}
	}
	if st.HintsShown == nil {
		st.HintsShown = map[string]int{}
	}
	return st
}

func (s *Store) SaveState(st State) error { return writeJSON(s.statePath(), st, 0o644) }
