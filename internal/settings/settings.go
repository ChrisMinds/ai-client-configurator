// Package settings persists the one thing the configurator remembers between
// launches: which upstream endpoint the user chose. API keys are never stored.
package settings

import (
	"encoding/json"
	"os"
	"path/filepath"

	"ai-client-configurator/internal/filetx"
)

type File struct {
	BaseURL string `json:"base_url"`
	// ModelSort stores the user's preferred ordering for fetched model lists.
	ModelSort string `json:"model_sort,omitempty"`
	// ClientPaths maps a client ID to a user-located executable path for
	// installs outside the standard locations detected automatically.
	ClientPaths map[string]string `json:"client_paths,omitempty"`
}

// Path returns %APPDATA%\ai-client-configurator\config.json on Windows.
func Path() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "ai-client-configurator", "config.json"), nil
}

// Load returns the saved settings, or a zero File when nothing is saved or the
// file cannot be parsed.
func Load() File {
	path, err := Path()
	if err != nil {
		return File{}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return File{}
	}
	var f File
	if err := json.Unmarshal(data, &f); err != nil {
		return File{}
	}
	return f
}

func Save(f File) error {
	path, err := Path()
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	return filetx.AtomicWrite(path, data, 0600)
}
