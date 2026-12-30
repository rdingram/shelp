package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

const cacheTTL = 30 * 24 * time.Hour

// cacheKey covers everything that shapes the answer, prompts included, so
// editing a prompt invalidates old entries.
func cacheKey(cfg config, r request, source docSource) string {
	parts := []any{cfg.BaseURL, cfg.Model, systemPrompt, userPrompt(r)}
	if r.Unsure {
		parts = append(parts, interpretPrompt)
	}
	if source != noDocs {
		parts = append(parts, source, docsPrompt, onlinePrompt, suggestPrompt, toolVersion(r.Tool))
	}
	data, _ := json.Marshal(parts)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func cachePath(key string) (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "shelp", key+".json"), nil
}

func readCache(key string) (answer, bool) {
	var ans answer
	path, err := cachePath(key)
	if err != nil {
		return ans, false
	}
	info, err := os.Stat(path)
	if err != nil || time.Since(info.ModTime()) > cacheTTL {
		return ans, false
	}
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, &ans) != nil {
		return answer{}, false
	}
	return ans, len(ans.Examples) > 0
}

// writeCache is best effort: a failure only means asking again next time.
func writeCache(key string, ans answer) {
	path, err := cachePath(key)
	if err != nil || os.MkdirAll(filepath.Dir(path), 0o700) != nil {
		return
	}
	if data, err := json.Marshal(ans); err == nil {
		_ = os.WriteFile(path, data, 0o600)
	}
}
