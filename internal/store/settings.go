package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"steel/internal/appdir"
)

const modelConfigKey = "model_config"

// GetGlobalContext reads the same AGENTS.md used for every provider's chat prompt.
func (s *Store) GetGlobalContext() (string, error) {
	if s.DataDir() == "" {
		return "", errors.New("missing data directory")
	}
	data, err := os.ReadFile(appdir.PathsFor(s.dataDir).AgentsMD)
	if errors.Is(err, os.ErrNotExist) || string(data) == appdir.DefaultAgentsMD {
		return "", nil
	}
	return string(data), err
}

// SaveGlobalContext replaces the file only after the entire draft is written,
// so a chat starting during a save never reads partially written instructions.
func (s *Store) SaveGlobalContext(previous, content string) error {
	current, err := s.GetGlobalContext()
	if err != nil {
		return err
	}
	if current != previous {
		return errors.New("AGENTS.md changed on disk")
	}
	tmp, err := os.CreateTemp(s.dataDir, ".AGENTS-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.WriteString(content); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), appdir.PathsFor(s.dataDir).AgentsMD)
}

func (s *Store) configFilePath() string {
	if s == nil || s.dataDir == "" {
		return ""
	}
	return filepath.Join(s.dataDir, "config.json")
}

func sanitizeModelConfig(cfg ModelConfig) ModelConfig {
	clean := ModelConfig{
		DefaultProviderID: strings.TrimSpace(cfg.DefaultProviderID),
		DefaultModelID:    strings.TrimSpace(cfg.DefaultModelID),
		DefaultEffort:     strings.TrimSpace(cfg.DefaultEffort),
		ProviderDefaults:  make(map[string]string),
		ProviderEfforts:   make(map[string]string),

		DisableTitleGeneration: cfg.DisableTitleGeneration,
		TitleProviderID:        strings.TrimSpace(cfg.TitleProviderID),
		TitleModelID:           strings.TrimSpace(cfg.TitleModelID),
		TitleEffort:            strings.TrimSpace(cfg.TitleEffort),
	}
	for k, v := range cfg.ProviderDefaults {
		pk := strings.TrimSpace(k)
		mv := strings.TrimSpace(v)
		if pk != "" && mv != "" {
			clean.ProviderDefaults[pk] = mv
		}
	}
	for k, v := range cfg.ProviderEfforts {
		pk := strings.TrimSpace(k)
		ev := strings.TrimSpace(v)
		if pk != "" && ev != "" {
			clean.ProviderEfforts[pk] = ev
		}
	}
	return clean
}

func (s *Store) writeConfigFile(cfg ModelConfig) error {
	path := s.configFilePath()
	if path == "" {
		return nil
	}
	payload, err := json.MarshalIndent(sanitizeModelConfig(cfg), "", "  ")
	if err != nil {
		return err
	}
	payload = append(payload, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, payload, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// GetModelConfig returns the persisted default model configuration, reading ~/.steel/config.json
// when present and falling back to SQLite app_settings.
func (s *Store) GetModelConfig() (ModelConfig, error) {
	if path := s.configFilePath(); path != "" {
		if data, err := os.ReadFile(path); err == nil && len(strings.TrimSpace(string(data))) > 0 {
			var fromFile ModelConfig
			if err := json.Unmarshal(data, &fromFile); err == nil {
				return sanitizeModelConfig(fromFile), nil
			}
		}
	}

	cfg := ModelConfig{
		ProviderDefaults: make(map[string]string),
		ProviderEfforts:  make(map[string]string),
	}

	var raw string
	err := s.db.QueryRow(`SELECT value_json FROM app_settings WHERE key = ?`, modelConfigKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return cfg, nil
	}
	if err != nil {
		return ModelConfig{}, err
	}

	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return ModelConfig{}, err
	}
	return sanitizeModelConfig(cfg), nil
}

// SaveModelConfig persists the overall default provider/model/effort and per-provider default models/efforts
// to both SQLite app_settings and ~/.steel/config.json.
func (s *Store) SaveModelConfig(cfg ModelConfig) (ModelConfig, error) {
	clean := sanitizeModelConfig(cfg)

	payload, err := json.Marshal(clean)
	if err != nil {
		return ModelConfig{}, err
	}
	now := nowUTC()
	_, err = s.db.Exec(
		`INSERT INTO app_settings (key, value_json, updated_at)
		 VALUES (?, ?, ?)
		 ON CONFLICT(key) DO UPDATE SET value_json = excluded.value_json, updated_at = excluded.updated_at`,
		modelConfigKey, string(payload), now,
	)
	if err != nil {
		return ModelConfig{}, err
	}
	if err := s.writeConfigFile(clean); err != nil {
		return ModelConfig{}, err
	}
	return clean, nil
}
