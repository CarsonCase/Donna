package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

type Config struct {
	ReportTimes     []string `json:"reportTimes"`
	Timezone        string   `json:"timezone"`
	DefaultModel    string   `json:"defaultModel"`
	LastNReports    int      `json:"lastNReports"`
	TelegramChatID  string   `json:"telegramChatID"`
	PushModules     []string `json:"pushModules"`
	ModulesDir      string   `json:"modulesDir"`
	DataDir         string   `json:"dataDir"`
	SynthesisPrompt string   `json:"synthesisPrompt"`
}

type Secrets struct {
	AnthropicAPIKey  string `json:"anthropicAPIKey"`
	TelegramBotToken string `json:"telegramBotToken"`
	DeployToken      string `json:"deployToken"`
}

type AppConfig struct {
	Config  Config
	Secrets Secrets
	BaseDir string // directory containing config files
}

func Load(baseDir string) (*AppConfig, error) {
	cfg := &AppConfig{BaseDir: baseDir}

	configPath := filepath.Join(baseDir, "config.json")
	if err := loadJSON(configPath, &cfg.Config); err != nil {
		return nil, fmt.Errorf("loading config.json: %w", err)
	}

	secretsPath := filepath.Join(baseDir, "secrets.json")
	if err := loadJSON(secretsPath, &cfg.Secrets); err != nil {
		return nil, fmt.Errorf("loading secrets.json: %w", err)
	}

	// Resolve relative paths against baseDir
	if !filepath.IsAbs(cfg.Config.ModulesDir) {
		cfg.Config.ModulesDir = filepath.Join(baseDir, cfg.Config.ModulesDir)
	}
	if !filepath.IsAbs(cfg.Config.DataDir) {
		cfg.Config.DataDir = filepath.Join(baseDir, cfg.Config.DataDir)
	}

	return cfg, nil
}

func loadJSON(path string, v interface{}) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}
