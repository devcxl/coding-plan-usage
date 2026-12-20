package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// appConfigDir is where the app looks for its config file:
// ~/.config/coding-plan-usage/config.json on Linux.
func appConfigDir(configDir string) string {
	return filepath.Join(configDir, "coding-plan-usage")
}

type fileConfig struct {
	RefreshSeconds int             `json:"refreshSeconds"`
	OpenCode       openCodeFile    `json:"opencode"`
	OpenDesign     openDesignFile  `json:"opendesign"`
	CommandCode    commandCodeFile `json:"commandcode"`
}

// Each provider's config accepts an array of accounts (the multi-account
// form) or a single object (the original one-account form). Unknown or empty
// entries are ignored so a template copied before filling it in still works
// as "not configured".

type rawOpenCodeAccount struct {
	Name   string `json:"name"`
	Label  string `json:"label"`
	APIKey string `json:"apiKey"`
}

type openCodeFile struct {
	Accounts []OpenCodeAccount
}

func (f *openCodeFile) UnmarshalJSON(b []byte) error {
	if len(bytes.TrimSpace(b)) == 0 || string(bytes.TrimSpace(b)) == "null" {
		return nil
	}
	var raws []rawOpenCodeAccount
	if bytes.HasPrefix(bytes.TrimSpace(b), []byte("[")) {
		if err := json.Unmarshal(b, &raws); err != nil {
			return err
		}
	} else {
		var one rawOpenCodeAccount
		if err := json.Unmarshal(b, &one); err != nil {
			return err
		}
		raws = []rawOpenCodeAccount{one}
	}
	for _, r := range raws {
		key := strings.TrimSpace(r.APIKey)
		if key == "" {
			continue
		}
		f.Accounts = append(f.Accounts, OpenCodeAccount{
			Name:   firstNonEmpty(r.Name, r.Label),
			APIKey: key,
		})
	}
	return nil
}

type rawOpenDesignAccount struct {
	Name        string `json:"name"`
	Label       string `json:"label"`
	ControlKey  string `json:"controlKey"`
	WorkspaceID string `json:"workspaceId"`
}

type openDesignFile struct {
	Accounts []OpenDesignAccount
}

func (f *openDesignFile) UnmarshalJSON(b []byte) error {
	if len(bytes.TrimSpace(b)) == 0 || string(bytes.TrimSpace(b)) == "null" {
		return nil
	}
	var raws []rawOpenDesignAccount
	if bytes.HasPrefix(bytes.TrimSpace(b), []byte("[")) {
		if err := json.Unmarshal(b, &raws); err != nil {
			return err
		}
	} else {
		var one rawOpenDesignAccount
		if err := json.Unmarshal(b, &one); err != nil {
			return err
		}
		raws = []rawOpenDesignAccount{one}
	}
	for _, r := range raws {
		key := strings.TrimSpace(r.ControlKey)
		if key == "" {
			continue
		}
		f.Accounts = append(f.Accounts, OpenDesignAccount{
			Name:        firstNonEmpty(r.Name, r.Label),
			ControlKey:  key,
			WorkspaceID: strings.TrimSpace(r.WorkspaceID),
		})
	}
	return nil
}

type rawCommandCodeAccount struct {
	Name   string `json:"name"`
	Label  string `json:"label"`
	APIKey string `json:"apiKey"`
}

type commandCodeFile struct {
	Accounts []CommandCodeAccount
}

func (f *commandCodeFile) UnmarshalJSON(b []byte) error {
	if len(bytes.TrimSpace(b)) == 0 || string(bytes.TrimSpace(b)) == "null" {
		return nil
	}
	var raws []rawCommandCodeAccount
	if bytes.HasPrefix(bytes.TrimSpace(b), []byte("[")) {
		if err := json.Unmarshal(b, &raws); err != nil {
			return err
		}
	} else {
		var one rawCommandCodeAccount
		if err := json.Unmarshal(b, &one); err != nil {
			return err
		}
		raws = []rawCommandCodeAccount{one}
	}
	for _, r := range raws {
		key := strings.TrimSpace(r.APIKey)
		if key == "" {
			continue
		}
		f.Accounts = append(f.Accounts, CommandCodeAccount{
			Name:   firstNonEmpty(r.Name, r.Label),
			APIKey: key,
		})
	}
	return nil
}

// loadCredentialConfig resolves credentials from:
//  1. environment variables (added as an account, deduplicated by key),
//  2. the app's config.json (an array of accounts per provider),
//  3. each tool's own local sign-in file when the config lists no accounts.
func loadCredentialConfig(home, configDir, dataDir string, getenv func(string) string) Config {
	cfg := Config{RefreshSeconds: 300}

	cfgPath := getenv("CODING_PLAN_USAGE_CONFIG")
	if cfgPath == "" {
		cfgPath = filepath.Join(appConfigDir(configDir), "config.json")
	}
	var fc fileConfig
	if err := readJSONFile(cfgPath, &fc); err == nil {
		if fc.RefreshSeconds > 0 {
			cfg.RefreshSeconds = fc.RefreshSeconds
		}
		cfg.OpenCodeAccounts = append(cfg.OpenCodeAccounts, fc.OpenCode.Accounts...)
		cfg.OpenDesignAccounts = append(cfg.OpenDesignAccounts, fc.OpenDesign.Accounts...)
		cfg.CommandCodeAccounts = append(cfg.CommandCodeAccounts, fc.CommandCode.Accounts...)
	}
	if cfg.RefreshSeconds < 30 {
		cfg.RefreshSeconds = 30
	}
	if cfg.RefreshSeconds > 3600 {
		cfg.RefreshSeconds = 3600
	}

	// Tool sign-in files supply accounts when the config lists none for
	// that provider.
	if len(cfg.OpenCodeAccounts) == 0 {
		cfg.OpenCodeAccounts = openCodeAccountsFromAuth(filepath.Join(dataDir, "opencode", "auth.json"))
	}
	if len(cfg.CommandCodeAccounts) == 0 {
		cfg.CommandCodeAccounts = commandCodeAccountsFromAuth(filepath.Join(home, ".commandcode", "auth.json"))
	}
	if len(cfg.OpenDesignAccounts) == 0 {
		cfg.OpenDesignAccounts = openDesignAccountsFromProfiles(filepath.Join(home, ".amr", "config.json"))
	}

	// Environment variables add an account named for their source; a key
	// already in the list is not added twice.
	if v := strings.TrimSpace(getenv("OPENCODE_GO_API_KEY")); v != "" {
		cfg.OpenCodeAccounts = prependUniqueOpenCode(cfg.OpenCodeAccounts, OpenCodeAccount{Name: "环境变量", APIKey: v})
	}
	if v := strings.TrimSpace(getenv("COMMANDCODE_API_KEY")); v != "" {
		cfg.CommandCodeAccounts = prependUniqueCommandCode(cfg.CommandCodeAccounts, CommandCodeAccount{Name: "环境变量", APIKey: v})
	}
	if v := strings.TrimSpace(getenv("OPENDESIGN_CONTROL_KEY")); v != "" {
		ws := strings.TrimSpace(getenv("OPENDESIGN_WORKSPACE_ID"))
		cfg.OpenDesignAccounts = prependUniqueOpenDesign(cfg.OpenDesignAccounts, OpenDesignAccount{Name: "环境变量", ControlKey: v, WorkspaceID: ws})
	} else if ws := strings.TrimSpace(getenv("OPENDESIGN_WORKSPACE_ID")); ws != "" && len(cfg.OpenDesignAccounts) > 0 && cfg.OpenDesignAccounts[0].WorkspaceID == "" {
		// A workspace variable alone applies to the first account.
		cfg.OpenDesignAccounts[0].WorkspaceID = ws
	}
	return cfg
}

func systemCredentialConfig() Config {
	home, _ := os.UserHomeDir()
	configDir, err := os.UserConfigDir()
	if err != nil || configDir == "" {
		configDir = filepath.Join(home, ".config")
	}
	dataDir := os.Getenv("XDG_DATA_HOME")
	if dataDir == "" {
		dataDir = filepath.Join(home, ".local", "share")
	}
	return loadCredentialConfig(home, configDir, dataDir, os.Getenv)
}

func (c Config) refreshInterval() time.Duration {
	if c.RefreshSeconds <= 0 {
		return 300 * time.Second
	}
	return time.Duration(c.RefreshSeconds) * time.Second
}

func prependUniqueOpenCode(list []OpenCodeAccount, acc OpenCodeAccount) []OpenCodeAccount {
	for _, a := range list {
		if strings.TrimSpace(a.APIKey) == acc.APIKey {
			return list
		}
	}
	return append([]OpenCodeAccount{acc}, list...)
}

func prependUniqueCommandCode(list []CommandCodeAccount, acc CommandCodeAccount) []CommandCodeAccount {
	for _, a := range list {
		if strings.TrimSpace(a.APIKey) == acc.APIKey {
			return list
		}
	}
	return append([]CommandCodeAccount{acc}, list...)
}

func prependUniqueOpenDesign(list []OpenDesignAccount, acc OpenDesignAccount) []OpenDesignAccount {
	for _, a := range list {
		if strings.TrimSpace(a.ControlKey) == acc.ControlKey && strings.TrimSpace(a.WorkspaceID) == acc.WorkspaceID {
			return list
		}
	}
	return append([]OpenDesignAccount{acc}, list...)
}

func readJSONFile(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(b))) == 0 {
		return os.ErrInvalid
	}
	return json.Unmarshal(b, v)
}

// openCodeAccountsFromAuth reads every OpenCode Go-like API entry in
// OpenCode's own auth.json. Entries named for the Go plan come first.
func openCodeAccountsFromAuth(path string) []OpenCodeAccount {
	var entries map[string]struct {
		Type string `json:"type"`
		Key  string `json:"key"`
	}
	if err := readJSONFile(path, &entries); err != nil {
		return nil
	}
	type candidate struct {
		rank int
		id   string
		key  string
	}
	var cands []candidate
	seen := map[string]bool{}
	for id, e := range entries {
		key := strings.TrimSpace(e.Key)
		lower := strings.ToLower(id)
		if key == "" || !strings.Contains(lower, "opencode") || seen[key] {
			continue
		}
		seen[key] = true
		rank := 4
		switch {
		case lower == "opencode-go":
			rank = 0
		case strings.Contains(lower, "opencode") && strings.Contains(lower, "go"):
			rank = 1
		case lower == "opencode":
			rank = 2
		}
		cands = append(cands, candidate{rank: rank, id: id, key: key})
	}
	sort.Slice(cands, func(i, j int) bool {
		if cands[i].rank != cands[j].rank {
			return cands[i].rank < cands[j].rank
		}
		return cands[i].id < cands[j].id
	})
	out := make([]OpenCodeAccount, 0, len(cands))
	for _, c := range cands {
		out = append(out, OpenCodeAccount{Name: c.id, APIKey: c.key})
	}
	return out
}

// commandCodeAccountsFromAuth reads the key `commandcode login` saved.
func commandCodeAccountsFromAuth(path string) []CommandCodeAccount {
	var a struct {
		APIKey string `json:"apiKey"`
		Key    string `json:"key"`
	}
	if err := readJSONFile(path, &a); err != nil {
		return nil
	}
	key := firstNonEmpty(a.APIKey, a.Key)
	if key == "" {
		return nil
	}
	return []CommandCodeAccount{{Name: "CLI 登录", APIKey: key}}
}

// openDesignAccountsFromProfiles reads the OpenDesign desktop app's sign-in
// from ~/.amr/config.json, read-only. profiles.prod comes first; other
// profiles are kept in name order as additional accounts.
func openDesignAccountsFromProfiles(path string) []OpenDesignAccount {
	var cfg struct {
		Profiles map[string]struct {
			ControlKey        string `json:"controlKey"`
			WorkspaceID       string `json:"workspaceId"`
			ActiveWorkspaceID string `json:"activeWorkspaceId"`
			Workspace         *struct {
				ID string `json:"id"`
			} `json:"workspace"`
			User *struct {
				Email string `json:"email"`
			} `json:"user"`
		} `json:"profiles"`
	}
	if err := readJSONFile(path, &cfg); err != nil {
		return nil
	}
	names := make([]string, 0, len(cfg.Profiles))
	for name := range cfg.Profiles {
		names = append(names, name)
	}
	sort.Strings(names)
	// prod first, then the rest.
	sort.SliceStable(names, func(i, j int) bool {
		if names[i] == "prod" {
			return true
		}
		if names[j] == "prod" {
			return false
		}
		return false
	})
	seen := map[string]bool{}
	var out []OpenDesignAccount
	for _, name := range names {
		p := cfg.Profiles[name]
		key := strings.TrimSpace(p.ControlKey)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		ws := firstNonEmpty(p.WorkspaceID, p.ActiveWorkspaceID)
		if ws == "" && p.Workspace != nil {
			ws = strings.TrimSpace(p.Workspace.ID)
		}
		label := ""
		if p.User != nil {
			label = strings.TrimSpace(p.User.Email)
		}
		if label == "" && name != "prod" {
			label = name
		}
		out = append(out, OpenDesignAccount{Name: label, ControlKey: key, WorkspaceID: ws})
	}
	return out
}
