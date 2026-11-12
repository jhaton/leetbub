package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFileWinsOverEnv(t *testing.T) {
	dir := t.TempDir()
	p := Paths{ConfigFile: filepath.Join(dir, "config.toml"), DataDir: dir, CacheDir: dir}
	if err := os.WriteFile(p.ConfigFile, []byte("[ai]\napi_key = \"from-file\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPENROUTER_API_KEY", "from-env")
	t.Setenv("LEETBUB_MODEL", "env/model")
	t.Setenv("OPENROUTER_MODEL", "other/model")

	cfg, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AI.APIKey != "from-file" {
		t.Errorf("api key = %q, want the file's value", cfg.AI.APIKey)
	}
	if cfg.AI.Model != "env/model" {
		t.Errorf("model = %q, want LEETBUB_MODEL to fill the empty setting", cfg.AI.Model)
	}
}

func TestEnvFillsMissingFile(t *testing.T) {
	dir := t.TempDir()
	p := Paths{ConfigFile: filepath.Join(dir, "config.toml"), DataDir: dir, CacheDir: dir}
	t.Setenv("OPENROUTER_API_KEY", "from-env")
	t.Setenv("LEETBUB_MODEL", "")
	t.Setenv("OPENROUTER_MODEL", "")

	cfg, err := Load(p) // writes the template, whose model/base_url are commented out
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AI.APIKey != "from-env" || cfg.AI.Model != DefaultModel {
		t.Errorf("got key %q model %q", cfg.AI.APIKey, cfg.AI.Model)
	}
}
