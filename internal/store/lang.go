package store

import "sort"

// langInfo maps LeetCode language slugs to file suffixes and chroma lexers.
var langInfo = map[string]struct{ suffix, lexer string }{
	"cpp":        {".cpp", "cpp"},
	"java":       {".java", "java"},
	"python":     {".python2.py", "python2"},
	"python3":    {".py", "python"},
	"pythondata": {".pandas.py", "python"},
	"c":          {".c", "c"},
	"csharp":     {".cs", "csharp"},
	"javascript": {".js", "javascript"},
	"typescript": {".ts", "typescript"},
	"php":        {".php", "php"},
	"swift":      {".swift", "swift"},
	"kotlin":     {".kt", "kotlin"},
	"dart":       {".dart", "dart"},
	"golang":     {".go", "go"},
	"ruby":       {".rb", "ruby"},
	"scala":      {".scala", "scala"},
	"rust":       {".rs", "rust"},
	"racket":     {".rkt", "racket"},
	"erlang":     {".erl", "erlang"},
	"elixir":     {".ex", "elixir"},
	"mysql":      {".mysql.sql", "mysql"},
	"mssql":      {".mssql.sql", "tsql"},
	"oraclesql":  {".oracle.sql", "plsql"},
	"postgresql": {".postgres.sql", "postgresql"},
	"bash":       {".sh", "bash"},
}

// FileSuffix returns the solution file suffix (including the dot) for a language slug.
func FileSuffix(lang string) string {
	if li, ok := langInfo[lang]; ok {
		return li.suffix
	}
	return "." + lang + ".txt"
}

// Lexer returns the chroma lexer name for a language slug.
func Lexer(lang string) string {
	if li, ok := langInfo[lang]; ok {
		return li.lexer
	}
	return lang
}

// Languages returns all known language slugs, sorted.
func Languages() []string {
	out := make([]string, 0, len(langInfo))
	for l := range langInfo {
		out = append(out, l)
	}
	sort.Strings(out)
	return out
}
