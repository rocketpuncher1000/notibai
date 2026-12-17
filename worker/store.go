package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/zalando/go-keyring"
)

const service, account, refreshAccount = "NotiBai", "github-token", "github-refresh"

// Config is everything saved on disk. The token is not part of it.
type Config struct {
	Folders   []string             `json:"folders"`
	Browser   string               `json:"browser"`
	Auth      string               `json:"auth"` // "gh" borrows the GitHub CLI sign-in
	ClientID  string               `json:"clientId"`
	Agent     string               `json:"agent"`      // started in herdr; "none" for a plain terminal
	Spaces    map[string]string    `json:"workspaces"` // task to herdr workspace
	Tool      string               `json:"tool"`       // used by the island's open button
	Ping      string               `json:"ping"`       // alert sound
	Terms     int                  `json:"terms"`      // version of the terms accepted
	ToastsOff bool                 `json:"toastsOff"`
	SoundOff  bool                 `json:"soundOff"`  // no ping for new tasks
	PopupOff  bool                 `json:"popupOff"`  // do not show a hidden widget for new tasks
	NewPRsOff bool                 `json:"newPrsOff"` // do not list new pull requests in cloned repositories
	Pinned    map[string]bool      `json:"pinned"`
	Muted     map[string]bool      `json:"muted"` // lower-case owner/repo kept out of the list and toasts
	Todos     map[string]bool      `json:"todos"` // folderKey of each scanned folder where TODO scanning is on
	Done      map[string]time.Time `json:"done"`
	Snoozed   map[string]time.Time `json:"snoozed"`
}

func configPath() (string, error) {
	dir, err := os.UserConfigDir()
	return filepath.Join(dir, "NotiBai", "config.json"), err
}

func loadConfig() Config {
	var c Config
	if p, err := configPath(); err == nil {
		if raw, err := os.ReadFile(p); err == nil && json.Unmarshal(raw, &c) != nil {
			os.Rename(p, p+".bad") // keep the unreadable file instead of overwriting it
			c = Config{}
		}
	}
	if c.Pinned == nil {
		c.Pinned = map[string]bool{}
	}
	if c.Muted == nil {
		c.Muted = map[string]bool{}
	}
	if c.Todos == nil {
		c.Todos = map[string]bool{}
	}
	if c.Done == nil {
		c.Done = map[string]time.Time{}
	}
	if c.Snoozed == nil {
		c.Snoozed = map[string]time.Time{}
	}
	if c.Spaces == nil {
		c.Spaces = map[string]string{}
	}
	if c.Agent == "" {
		c.Agent = "claude"
	}
	return c
}

func emptyConfig() Config {
	return Config{Pinned: map[string]bool{}, Muted: map[string]bool{}, Todos: map[string]bool{}, Done: map[string]time.Time{}, Snoozed: map[string]time.Time{}, Spaces: map[string]string{}, Agent: "claude"}
}

// wipe removes the saved sign-in and the settings file.
func wipe() error {
	p, err := configPath()
	if err != nil {
		return err
	}
	for _, f := range []string{p, p + ".bad", p + ".tmp"} {
		if err := os.Remove(f); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	os.Remove(filepath.Dir(p)) // only if nothing else is in it
	return errors.Join(forget(account), forget(refreshAccount))
}

func saveConfig(c Config) error {
	p, err := configPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(p+".tmp", raw, 0o600); err != nil {
		return err
	}
	return os.Rename(p+".tmp", p)
}

func secret(name string) string {
	v, _ := keyring.Get(service, name)
	return v
}

func saveTokens(access, refresh string) error {
	if err := keyring.Set(service, account, access); err != nil {
		return err
	}
	if refresh == "" {
		return forget(refreshAccount)
	}
	return keyring.Set(service, refreshAccount, refresh)
}

func forget(name string) error {
	err := keyring.Delete(service, name)
	if errors.Is(err, keyring.ErrNotFound) {
		return nil
	}
	return err
}
