package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

type ASRConfig struct {
	Provider   string `json:"provider"`
	RuntimeDir string `json:"runtimeDir"`
	ServerPath string `json:"serverPath"`
	ModelDir   string `json:"modelDir"`
	Language   string `json:"language"`
}

type LLMConfig struct {
	Enabled          bool   `json:"enabled"`
	BaseURL          string `json:"baseUrl"`
	Model            string `json:"model"`
	APIKey           string `json:"apiKey"`
	APIKeyEnv        string `json:"apiKeyEnv"`
	DisableThinking  bool   `json:"disableThinking"`
	TimeoutSeconds   int    `json:"timeoutSeconds"`
	MinCharsToPolish int    `json:"minCharsToPolish"`
}

type Config struct {
	ASR                    ASRConfig `json:"asr"`
	LLM                    LLMConfig `json:"llm"`
	InputDevice            string    `json:"inputDevice"`
	Hotkey                 string    `json:"hotkey"`
	CancelHotkey           string    `json:"cancelHotkey"`
	VocabPath              string    `json:"vocabPath"`
	PasteRestoreDelayMs    int       `json:"pasteRestoreDelayMs"`
	SilenceAutoStopSeconds int       `json:"silenceAutoStopSeconds"`
}

func Default() Config {
	home, _ := os.UserHomeDir()
	return Config{
		ASR: ASRConfig{
			Provider: "omni",
			Language: "zh",
		},
		LLM: LLMConfig{
			Enabled:          true,
			BaseURL:          "https://opencode.ai/inference/go/openai/v1",
			Model:            "deepseek-v4.1-flash",
			APIKey:           "",
			APIKeyEnv:        "OPENCODE_API_KEY",
			DisableThinking:  true,
			TimeoutSeconds:   120,
			MinCharsToPolish: 4,
		},
		Hotkey:                 "alt+space",
		CancelHotkey:           "escape",
		VocabPath:              filepath.Join(home, ".config", "echogo", "vocab.txt"),
		PasteRestoreDelayMs:    150,
		SilenceAutoStopSeconds: 60,
	}
}

func Dir() string {
	if dir := strings.TrimSpace(os.Getenv("ECHOGO_CONFIG_DIR")); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ".echogo"
	}
	return filepath.Join(home, ".config", "echogo")
}

func Path() string { return filepath.Join(Dir(), "config.json") }

func HistoryPath() string { return filepath.Join(Dir(), "history", "entries.jsonl") }

// Load reads config.json over the defaults, creating the file on first run.
func Load() (Config, error) {
	cfg := Default()
	dir := Dir()
	path := Path()
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return cfg, err
		}
		raw, err := json.MarshalIndent(cfg, "", "  ")
		if err != nil {
			return cfg, err
		}
		if err := os.WriteFile(path, append(raw, '\n'), 0o600); err != nil {
			return cfg, err
		}
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Default(), err
	}
	cfg.Normalize(homeDir())
	return cfg, nil
}

func homeDir() string {
	h, _ := os.UserHomeDir()
	return h
}

func (c *Config) Normalize(home string) {
	if c.ASR.Provider == "" {
		c.ASR.Provider = "omni"
	}
	if c.LLM.BaseURL == "" {
		c.LLM.BaseURL = "https://opencode.ai/inference/go/openai/v1"
	}
	if c.LLM.Model == "" {
		c.LLM.Model = "deepseek-v4.1-flash"
	}
	if c.LLM.APIKeyEnv == "" {
		c.LLM.APIKeyEnv = "OPENCODE_API_KEY"
	}
	if c.LLM.TimeoutSeconds <= 0 {
		c.LLM.TimeoutSeconds = 120
	}
	if c.LLM.MinCharsToPolish <= 0 {
		c.LLM.MinCharsToPolish = 4
	}
	if c.Hotkey == "" {
		c.Hotkey = "alt+space"
	}
	if c.CancelHotkey == "" {
		c.CancelHotkey = "escape"
	}
	if c.VocabPath == "" && home != "" {
		c.VocabPath = filepath.Join(home, ".config", "echogo", "vocab.txt")
	}
	if c.PasteRestoreDelayMs < 80 {
		c.PasteRestoreDelayMs = 80
	}
	if c.SilenceAutoStopSeconds < 0 {
		c.SilenceAutoStopSeconds = 0
	}
}

// ResolvedLLMKey prefers the config's apiKey, then apiKeyEnv from the process
// environment (or env in tests), then the same variable from ~/.config/echogo/env,
// which GUI launches read because LaunchServices does not pass shell exports.
func (c Config) ResolvedLLMKey(env map[string]string) string {
	if key := strings.TrimSpace(c.LLM.APIKey); key != "" {
		return key
	}
	name := strings.TrimSpace(c.LLM.APIKeyEnv)
	if name == "" {
		return ""
	}
	if env != nil {
		if v := strings.TrimSpace(env[name]); v != "" {
			return v
		}
	} else if v := strings.TrimSpace(os.Getenv(name)); v != "" {
		return v
	}
	return strings.TrimSpace(readEnvFile()[name])
}

func readEnvFile() map[string]string {
	out := map[string]string{}
	data, err := os.ReadFile(filepath.Join(Dir(), "env"))
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok {
			k = strings.TrimSpace(strings.TrimPrefix(k, "export "))
			out[k] = strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	return out
}
