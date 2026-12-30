package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

const (
	defaultBaseURL = "https://openrouter.ai/api/v1"
	defaultModel   = "anthropic/claude-haiku-5.5"
)

type config struct {
	APIKey  string `json:"api_key,omitempty"`
	BaseURL string `json:"base_url,omitempty"`
	Model   string `json:"model,omitempty"`
}

func configPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "shelp", "config.json"), nil
}

// loadConfig reads the saved settings, filling in defaults.
func loadConfig() (config, error) {
	var c config
	path, err := configPath()
	if err != nil {
		return c, err
	}
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return c, err
	}
	if err == nil {
		if err := json.Unmarshal(data, &c); err != nil {
			return c, fmt.Errorf("cannot read %s: %w", path, err)
		}
	}
	c.BaseURL = normalizeURL(firstNonEmpty(c.BaseURL, defaultBaseURL))
	c.Model = firstNonEmpty(c.Model, defaultModel)
	return c, nil
}

func (c config) save() (string, error) {
	path, err := configPath()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return "", err
	}
	// Replace the file rather than rewriting it, so the key is never stored
	// under looser permissions left by an earlier copy.
	tmp, err := os.CreateTemp(filepath.Dir(path), ".config-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(append(data, '\n'))
	if err := errors.Join(err, tmp.Close()); err != nil {
		return "", err
	}
	return path, os.Rename(tmp.Name(), path)
}

// resolve applies the -m flag and environment variables over saved settings.
// A key is only ever used with the endpoint it belongs to.
func (c config) resolve(modelFlag string) config {
	out := config{
		BaseURL: normalizeURL(firstNonEmpty(os.Getenv("SHELP_BASE_URL"), c.BaseURL)),
		Model:   firstNonEmpty(modelFlag, os.Getenv("SHELP_MODEL"), c.Model),
		APIKey:  strings.TrimSpace(os.Getenv("SHELP_API_KEY")),
	}
	if out.APIKey == "" && isOpenRouter(out.BaseURL) {
		out.APIKey = strings.TrimSpace(os.Getenv("OPENROUTER_API_KEY"))
	}
	if out.APIKey == "" && out.BaseURL == c.BaseURL {
		out.APIKey = c.APIKey
	}
	return out
}

func isOpenRouter(baseURL string) bool {
	u, err := url.Parse(baseURL)
	return err == nil && u.Hostname() == "openrouter.ai"
}

func normalizeURL(s string) string {
	return strings.TrimRight(strings.TrimSpace(s), "/")
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}
