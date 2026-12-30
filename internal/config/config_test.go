package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadCreatesDefaultFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ECHOGO_CONFIG_DIR", dir)
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ASR.Provider != "omni" || cfg.LLM.Model != "deepseek-v4.1-flash" || cfg.LLM.APIKeyEnv != "OPENCODE_API_KEY" || !cfg.LLM.DisableThinking || cfg.Hotkey != "alt+space" {
		t.Fatalf("defaults not applied: %+v", cfg)
	}
	info, err := os.Stat(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("config.json mode = %o, want 600", perm)
	}
}

func TestLoadPartialOverrides(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ECHOGO_CONFIG_DIR", dir)
	raw := `{"llm":{"enabled":false,"model":"other"},"asr":{"language":"en"},"hotkey":"alt+e"}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.LLM.Enabled || cfg.LLM.Model != "other" {
		t.Errorf("llm override lost: %+v", cfg.LLM)
	}
	if cfg.LLM.BaseURL != "https://opencode.ai/inference/go/openai/v1" {
		t.Errorf("baseUrl default lost: %q", cfg.LLM.BaseURL)
	}
	if cfg.ASR.Language != "en" || cfg.ASR.Provider != "omni" {
		t.Errorf("asr merge wrong: %+v", cfg.ASR)
	}
	if cfg.Hotkey != "alt+e" {
		t.Errorf("hotkey = %q", cfg.Hotkey)
	}
}

func TestLoadMigratesLegacyMinCharsToPolish(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ECHOGO_CONFIG_DIR", dir)
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"llm":{"minCharsToPolish":4}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.LLM.MinCharsToPolish != 1 {
		t.Errorf("minCharsToPolish = %d, want 1", cfg.LLM.MinCharsToPolish)
	}
	if d := Default(); d.LLM.MinCharsToPolish != 1 {
		t.Errorf("default minCharsToPolish = %d, want 1", d.LLM.MinCharsToPolish)
	}
}

func TestLoadNormalizesASRProvider(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ECHOGO_CONFIG_DIR", dir)
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"asr":{"provider":"Tiny"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ASR.Provider != ASRProviderTinyASR {
		t.Errorf("provider = %q, want %q", cfg.ASR.Provider, ASRProviderTinyASR)
	}
}

func TestLoadReportsMalformedJSON(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ECHOGO_CONFIG_DIR", dir)
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "unexpected end") {
		t.Fatalf("err = %v, want JSON syntax error", err)
	}
}

func TestResolvedLLMKeyPrefersConfigThenEnv(t *testing.T) {
	cfg := Default()
	if got := cfg.ResolvedLLMKey(map[string]string{"OPENCODE_API_KEY": " env-key "}); got != "env-key" {
		t.Errorf("env key = %q", got)
	}
	cfg.LLM.APIKey = " file-key "
	if got := cfg.ResolvedLLMKey(map[string]string{"OPENCODE_API_KEY": "env-key"}); got != "file-key" {
		t.Errorf("config key = %q", got)
	}
}

func TestResolvedLLMKeyReadsEnvFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ECHOGO_CONFIG_DIR", dir)
	if err := os.WriteFile(filepath.Join(dir, "env"), []byte("# key\nexport OPENCODE_API_KEY=\"file-key\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := Default()
	if got := cfg.ResolvedLLMKey(map[string]string{}); got != "file-key" {
		t.Errorf("env file key = %q", got)
	}
	if got := cfg.ResolvedLLMKey(map[string]string{"OPENCODE_API_KEY": "proc-key"}); got != "proc-key" {
		t.Errorf("process env should win: %q", got)
	}
}
