// Package config loads leetbub settings from ~/.config/leetbub/config.toml,
// falling back to environment variables for settings the file leaves empty.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

const (
	DefaultLanguage = "python3"
	DefaultModel    = "anthropic/claude-sonnet-4.5"
	DefaultBaseURL  = "https://openrouter.ai/api/v1"
)

type Config struct {
	Language     string         `toml:"language"`
	SolutionsDir string         `toml:"solutions_dir"`
	Editor       string         `toml:"editor"`
	AutoPairs    bool           `toml:"auto_pairs"`
	Images       string         `toml:"images"`
	InvertImages bool           `toml:"invert_images"`
	LeetCode     LeetCodeConfig `toml:"leetcode"`
	AI           AIConfig       `toml:"ai"`
	Voice        VoiceConfig    `toml:"voice"`
}

// VoiceConfig enables the optional PersonaPlex voice tutor.
type VoiceConfig struct {
	// Command runs personaplex-mlx's local mode; leetbub appends --voice and
	// --text-prompt. Empty disables voice.
	Command string `toml:"command"`
	Voice   string `toml:"voice"`
}

// VoiceCommand returns the voice command split into argv with ~ expanded.
func (c *Config) VoiceCommand() []string {
	f := strings.Fields(c.Voice.Command)
	if len(f) > 0 {
		f[0] = ExpandHome(f[0])
	}
	return f
}

type LeetCodeConfig struct {
	Session   string `toml:"session"`
	CSRFToken string `toml:"csrftoken"`
	// Browser to import cookies from: "auto", "brave-origin", "brave", "chrome", or "none".
	Browser string `toml:"browser"`
}

type AIConfig struct {
	APIKey  string `toml:"api_key"`
	Model   string `toml:"model"`
	BaseURL string `toml:"base_url"`
}

// Paths groups the XDG-style directories leetbub uses.
type Paths struct {
	ConfigFile string
	DataDir    string
	CacheDir   string
}

func xdg(env, fallback string) string {
	if v := os.Getenv(env); v != "" {
		return filepath.Join(v, "leetbub")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, fallback, "leetbub")
}

func DefaultPaths() Paths {
	return Paths{
		ConfigFile: filepath.Join(xdg("XDG_CONFIG_HOME", ".config"), "config.toml"),
		DataDir:    xdg("XDG_DATA_HOME", filepath.Join(".local", "share")),
		CacheDir:   xdg("XDG_CACHE_HOME", ".cache"),
	}
}

const template = `# leetbub configuration
#
# Values set here win over environment variables; the env vars noted below
# only fill in settings left empty or commented out.

# Default LeetCode language slug for new problems (python3, cpp, golang, rust, java, ...).
# Override per session with :lang <slug> or <space>cl. Env: LEETBUB_LANGUAGE
# language = "python3"

# Where solution files are written: <id>.<slug>.<ext>
solutions_dir = "~/.local/share/leetbub/solutions"

# Command used by <space>e. Falls back to $VISUAL, $EDITOR, nvim, vim, vi.
editor = ""

# Auto-close brackets and quotes in the editor (toggle with <space>up).
auto_pairs = true

# Inline images in the description via the kitty graphics protocol
# (Ghostty, kitty, WezTerm). auto = detect, on = force, off = show links.
images = "auto"
# Recolor images for the dark theme; false keeps LeetCode's original white images.
invert_images = true

[leetcode]
# Cookies are auto-imported from your browser when these are empty.
# Env: LEETCODE_SESSION, LEETCODE_CSRFTOKEN
session = ""
csrftoken = ""
# auto | brave-origin | brave | chrome | none
browser = "auto"

[ai]
# OpenRouter. Env: OPENROUTER_API_KEY, LEETBUB_MODEL (or OPENROUTER_MODEL), OPENROUTER_BASE_URL
api_key = ""
# model = "anthropic/claude-sonnet-4.5"
# base_url = "https://openrouter.ai/api/v1"

[voice]
# Optional voice tutor (<space>vv) using PersonaPlex through personaplex-mlx.
# Run scripts/setup-voice.sh in the leetbub repo to install it and fill this in.
# Use headphones: no echo cancellation.
# command = "/path/to/leetbub/.personaplex/.venv/bin/python -m personaplex_mlx.local -q 8"
# Voice preset: random (a different one each start), or NATF0-3, NATM0-3,
# VARF0-4, VARM0-4. Audition them with <space>vp.
# voice = "random"
`

// Load reads the config file (creating a commented template when missing),
// fills settings the file leaves empty from environment variables, then
// applies defaults. The file always wins over the environment.
func Load(p Paths) (*Config, error) {
	// Defaults survive keys missing from the file.
	cfg := &Config{AutoPairs: true, Images: "auto", InvertImages: true}
	data, err := os.ReadFile(p.ConfigFile)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if mkErr := os.MkdirAll(filepath.Dir(p.ConfigFile), 0o755); mkErr == nil {
			_ = os.WriteFile(p.ConfigFile, []byte(template), 0o644)
		}
	case err != nil:
		return nil, err
	default:
		if _, err := toml.Decode(string(data), cfg); err != nil {
			return nil, err
		}
	}

	envFallback(&cfg.Language, "LEETBUB_LANGUAGE")
	envFallback(&cfg.LeetCode.Session, "LEETCODE_SESSION")
	envFallback(&cfg.LeetCode.CSRFToken, "LEETCODE_CSRFTOKEN")
	envFallback(&cfg.AI.APIKey, "OPENROUTER_API_KEY")
	envFallback(&cfg.AI.Model, "LEETBUB_MODEL", "OPENROUTER_MODEL")
	envFallback(&cfg.AI.BaseURL, "OPENROUTER_BASE_URL")

	if cfg.Language == "" {
		cfg.Language = DefaultLanguage
	}
	if cfg.SolutionsDir == "" {
		cfg.SolutionsDir = filepath.Join(p.DataDir, "solutions")
	}
	cfg.SolutionsDir = ExpandHome(cfg.SolutionsDir)
	switch cfg.Images {
	case "auto", "on", "off":
	default:
		return nil, fmt.Errorf("images = %q: want auto, on, or off", cfg.Images)
	}
	if cfg.LeetCode.Browser == "" {
		cfg.LeetCode.Browser = "auto"
	}
	if cfg.AI.Model == "" {
		cfg.AI.Model = DefaultModel
	}
	if cfg.AI.BaseURL == "" {
		cfg.AI.BaseURL = DefaultBaseURL
	}
	if cfg.Voice.Voice == "" {
		cfg.Voice.Voice = "random"
	}
	return cfg, nil
}

// envFallback sets *dst from the first non-empty env var, only if the config
// file left it empty.
func envFallback(dst *string, keys ...string) {
	if strings.TrimSpace(*dst) != "" {
		return
	}
	for _, k := range keys {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			*dst = v
			return
		}
	}
}

func ExpandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, strings.TrimPrefix(p, "~"))
	}
	return p
}

// EditorCommand returns the external editor command line split into argv.
func (c *Config) EditorCommand() []string {
	for _, cand := range []string{c.Editor, os.Getenv("VISUAL"), os.Getenv("EDITOR")} {
		if f := strings.Fields(cand); len(f) > 0 {
			return f
		}
	}
	for _, bin := range []string{"nvim", "vim", "vi"} {
		if _, err := exec.LookPath(bin); err == nil {
			return []string{bin}
		}
	}
	return []string{"vi"}
}
