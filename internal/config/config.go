package config

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/devcxl/coding-plan-usage/internal/model"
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
	Accounts []model.OpenCodeAccount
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
		f.Accounts = append(f.Accounts, model.OpenCodeAccount{
			Name:   model.FirstNonEmpty(r.Name, r.Label),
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
	Accounts []model.OpenDesignAccount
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
		f.Accounts = append(f.Accounts, model.OpenDesignAccount{
			Name:        model.FirstNonEmpty(r.Name, r.Label),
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
	Accounts []model.CommandCodeAccount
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
		f.Accounts = append(f.Accounts, model.CommandCodeAccount{
			Name:   model.FirstNonEmpty(r.Name, r.Label),
			APIKey: key,
		})
	}
	return nil
}

// managedAccountsFile is accounts.json, the accounts the app adds itself
// from its in-app login (kept separate from the user-written config.json).
type managedAccountsFile struct {
	OpenCode    []fileAccount `json:"opencode,omitempty"`
	OpenDesign  []fileAccount `json:"opendesign,omitempty"`
	CommandCode []fileAccount `json:"commandcode,omitempty"`
}

type fileAccount struct {
	Name        string `json:"name,omitempty"`
	APIKey      string `json:"apiKey,omitempty"`
	ControlKey  string `json:"controlKey,omitempty"`
	WorkspaceID string `json:"workspaceId,omitempty"`
}

func ManagedAccountsPath(configDir string) string {
	return filepath.Join(appConfigDir(configDir), "accounts.json")
}

func SystemManagedAccountsPath() string {
	return ManagedAccountsPath(systemConfigDir())
}

func ReadManagedAccounts(path string) managedAccountsFile {
	var mf managedAccountsFile
	_ = readJSONFile(path, &mf)
	return mf
}

func updateManagedAccounts(path string, mutate func(*managedAccountsFile) error) error {
	mf := ReadManagedAccounts(path)
	if err := mutate(&mf); err != nil {
		return err
	}
	b, err := json.MarshalIndent(mf, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func upsertFileAccount(list []fileAccount, acc fileAccount, same func(a, b fileAccount) bool) []fileAccount {
	for i, x := range list {
		if !same(x, acc) {
			continue
		}
		if acc.Name != "" {
			x.Name = acc.Name
		}
		if acc.WorkspaceID != "" {
			x.WorkspaceID = acc.WorkspaceID
		}
		list[i] = x
		return list
	}
	return append(list, acc)
}

// AddManagedOpenDesignAccount adds (or updates) an OpenDesign account in
// accounts.json, read-modify-write so other providers' managed accounts stay.
func AddManagedOpenDesignAccount(path string, acc model.OpenDesignAccount) error {
	acc.ControlKey = strings.TrimSpace(acc.ControlKey)
	acc.WorkspaceID = strings.TrimSpace(acc.WorkspaceID)
	acc.Name = strings.TrimSpace(acc.Name)
	if acc.ControlKey == "" {
		return os.ErrInvalid
	}
	return updateManagedAccounts(path, func(mf *managedAccountsFile) error {
		mf.OpenDesign = upsertFileAccount(mf.OpenDesign, fileAccount{
			Name: acc.Name, ControlKey: acc.ControlKey, WorkspaceID: acc.WorkspaceID,
		}, func(a, b fileAccount) bool {
			return strings.TrimSpace(a.ControlKey) == strings.TrimSpace(b.ControlKey)
		})
		return nil
	})
}

// AddManagedOpenCodeAccount adds (or updates) an OpenCode Go API key.
func AddManagedOpenCodeAccount(path string, acc model.OpenCodeAccount) error {
	acc.APIKey = strings.TrimSpace(acc.APIKey)
	acc.Name = strings.TrimSpace(acc.Name)
	if acc.APIKey == "" {
		return os.ErrInvalid
	}
	return updateManagedAccounts(path, func(mf *managedAccountsFile) error {
		mf.OpenCode = upsertFileAccount(mf.OpenCode, fileAccount{
			Name: acc.Name, APIKey: acc.APIKey,
		}, func(a, b fileAccount) bool {
			return strings.TrimSpace(a.APIKey) == strings.TrimSpace(b.APIKey)
		})
		return nil
	})
}

// AddManagedCommandCodeAccount adds (or updates) a Command Code API key.
func AddManagedCommandCodeAccount(path string, acc model.CommandCodeAccount) error {
	acc.APIKey = strings.TrimSpace(acc.APIKey)
	acc.Name = strings.TrimSpace(acc.Name)
	if acc.APIKey == "" {
		return os.ErrInvalid
	}
	return updateManagedAccounts(path, func(mf *managedAccountsFile) error {
		mf.CommandCode = upsertFileAccount(mf.CommandCode, fileAccount{
			Name: acc.Name, APIKey: acc.APIKey,
		}, func(a, b fileAccount) bool {
			return strings.TrimSpace(a.APIKey) == strings.TrimSpace(b.APIKey)
		})
		return nil
	})
}

// LoadCredentialConfig resolves credentials from:
//  1. environment variables (added as an account, deduplicated by key),
//  2. the app's config.json (an array of accounts per provider),
//  3. each tool's own local sign-in file when the config lists no accounts.
func LoadCredentialConfig(home, configDir, dataDir string, getenv func(string) string) model.Config {
	cfg := model.Config{RefreshSeconds: 300}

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
	// Program-managed accounts (added from the in-app login) sit beside the
	// hand-written config and merge with it.
	mf := ReadManagedAccounts(ManagedAccountsPath(configDir))
	for _, x := range mf.OpenCode {
		if key := strings.TrimSpace(x.APIKey); key != "" {
			cfg.OpenCodeAccounts = appendUniqueOpenCode(cfg.OpenCodeAccounts, model.OpenCodeAccount{Name: strings.TrimSpace(x.Name), APIKey: key})
		}
	}
	for _, x := range mf.OpenDesign {
		if key := strings.TrimSpace(x.ControlKey); key != "" {
			cfg.OpenDesignAccounts = appendUniqueOpenDesign(cfg.OpenDesignAccounts, model.OpenDesignAccount{Name: strings.TrimSpace(x.Name), ControlKey: key, WorkspaceID: strings.TrimSpace(x.WorkspaceID)})
		}
	}
	for _, x := range mf.CommandCode {
		if key := strings.TrimSpace(x.APIKey); key != "" {
			cfg.CommandCodeAccounts = appendUniqueCommandCode(cfg.CommandCodeAccounts, model.CommandCodeAccount{Name: strings.TrimSpace(x.Name), APIKey: key})
		}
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
	// OpenDesign accounts from the desktop app, the in-app login and the
	// config all merge; an account whose control key is already listed wins.
	for _, acc := range openDesignAccountsFromProfiles(filepath.Join(home, ".amr", "config.json")) {
		if !hasOpenDesignControlKey(cfg.OpenDesignAccounts, acc.ControlKey) {
			cfg.OpenDesignAccounts = append(cfg.OpenDesignAccounts, acc)
		}
	}

	// Environment variables add an account named for their source; a key
	// already in the list is not added twice.
	if v := strings.TrimSpace(getenv("OPENCODE_GO_API_KEY")); v != "" {
		cfg.OpenCodeAccounts = prependUniqueOpenCode(cfg.OpenCodeAccounts, model.OpenCodeAccount{Name: "环境变量", APIKey: v})
	}
	if v := strings.TrimSpace(getenv("COMMANDCODE_API_KEY")); v != "" {
		cfg.CommandCodeAccounts = prependUniqueCommandCode(cfg.CommandCodeAccounts, model.CommandCodeAccount{Name: "环境变量", APIKey: v})
	}
	if v := strings.TrimSpace(getenv("OPENDESIGN_CONTROL_KEY")); v != "" {
		ws := strings.TrimSpace(getenv("OPENDESIGN_WORKSPACE_ID"))
		cfg.OpenDesignAccounts = prependUniqueOpenDesign(cfg.OpenDesignAccounts, model.OpenDesignAccount{Name: "环境变量", ControlKey: v, WorkspaceID: ws})
	} else if ws := strings.TrimSpace(getenv("OPENDESIGN_WORKSPACE_ID")); ws != "" && len(cfg.OpenDesignAccounts) > 0 && cfg.OpenDesignAccounts[0].WorkspaceID == "" {
		// A workspace variable alone applies to the first account.
		cfg.OpenDesignAccounts[0].WorkspaceID = ws
	}
	return cfg
}

func systemConfigDir() string {
	configDir, err := os.UserConfigDir()
	if err == nil && configDir != "" {
		return configDir
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config")
}

func SystemCredentialConfig() model.Config {
	home, _ := os.UserHomeDir()
	dataDir := os.Getenv("XDG_DATA_HOME")
	if dataDir == "" {
		dataDir = filepath.Join(home, ".local", "share")
	}
	return LoadCredentialConfig(home, systemConfigDir(), dataDir, os.Getenv)
}

// savedUIState is the app's small UI state, kept beside config.json:
// which provider cards the user collapsed.
type savedUIState struct {
	Collapsed map[string]bool `json:"collapsed"`
}

func SystemUIStatePath() string {
	return filepath.Join(appConfigDir(systemConfigDir()), "ui-state.json")
}

func LoadSavedUIState(path string) map[string]bool {
	var st savedUIState
	if err := readJSONFile(path, &st); err != nil {
		return nil
	}
	return st.Collapsed
}

func SaveUIState(path string, collapsed map[string]bool) error {
	b, err := json.MarshalIndent(savedUIState{Collapsed: collapsed}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o600)
}

func prependUniqueOpenCode(list []model.OpenCodeAccount, acc model.OpenCodeAccount) []model.OpenCodeAccount {
	for _, a := range list {
		if strings.TrimSpace(a.APIKey) == acc.APIKey {
			return list
		}
	}
	return append([]model.OpenCodeAccount{acc}, list...)
}

func prependUniqueCommandCode(list []model.CommandCodeAccount, acc model.CommandCodeAccount) []model.CommandCodeAccount {
	for _, a := range list {
		if strings.TrimSpace(a.APIKey) == acc.APIKey {
			return list
		}
	}
	return append([]model.CommandCodeAccount{acc}, list...)
}

func prependUniqueOpenDesign(list []model.OpenDesignAccount, acc model.OpenDesignAccount) []model.OpenDesignAccount {
	for _, a := range list {
		if strings.TrimSpace(a.ControlKey) == acc.ControlKey && strings.TrimSpace(a.WorkspaceID) == acc.WorkspaceID {
			return list
		}
	}
	return append([]model.OpenDesignAccount{acc}, list...)
}

func appendUniqueOpenCode(list []model.OpenCodeAccount, acc model.OpenCodeAccount) []model.OpenCodeAccount {
	for _, a := range list {
		if strings.TrimSpace(a.APIKey) == strings.TrimSpace(acc.APIKey) {
			return list
		}
	}
	return append(list, acc)
}

func appendUniqueCommandCode(list []model.CommandCodeAccount, acc model.CommandCodeAccount) []model.CommandCodeAccount {
	for _, a := range list {
		if strings.TrimSpace(a.APIKey) == strings.TrimSpace(acc.APIKey) {
			return list
		}
	}
	return append(list, acc)
}

func appendUniqueOpenDesign(list []model.OpenDesignAccount, acc model.OpenDesignAccount) []model.OpenDesignAccount {
	for _, a := range list {
		if strings.TrimSpace(a.ControlKey) == strings.TrimSpace(acc.ControlKey) && strings.TrimSpace(a.WorkspaceID) == strings.TrimSpace(acc.WorkspaceID) {
			return list
		}
	}
	return append(list, acc)
}

func hasOpenDesignControlKey(list []model.OpenDesignAccount, key string) bool {
	key = strings.TrimSpace(key)
	if key == "" {
		return true
	}
	for _, a := range list {
		if strings.TrimSpace(a.ControlKey) == key {
			return true
		}
	}
	return false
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
func openCodeAccountsFromAuth(path string) []model.OpenCodeAccount {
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
	out := make([]model.OpenCodeAccount, 0, len(cands))
	for _, c := range cands {
		out = append(out, model.OpenCodeAccount{Name: c.id, APIKey: c.key})
	}
	return out
}

// commandCodeAccountsFromAuth reads the key `commandcode login` saved.
func commandCodeAccountsFromAuth(path string) []model.CommandCodeAccount {
	var a struct {
		APIKey string `json:"apiKey"`
		Key    string `json:"key"`
	}
	if err := readJSONFile(path, &a); err != nil {
		return nil
	}
	key := model.FirstNonEmpty(a.APIKey, a.Key)
	if key == "" {
		return nil
	}
	return []model.CommandCodeAccount{{Name: "CLI 登录", APIKey: key}}
}

// openDesignAccountsFromProfiles reads the OpenDesign desktop app's sign-in
// from ~/.amr/config.json, read-only. profiles.prod comes first; other
// profiles are kept in name order as additional accounts.
func openDesignAccountsFromProfiles(path string) []model.OpenDesignAccount {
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
	var out []model.OpenDesignAccount
	for _, name := range names {
		p := cfg.Profiles[name]
		key := strings.TrimSpace(p.ControlKey)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		ws := model.FirstNonEmpty(p.WorkspaceID, p.ActiveWorkspaceID)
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
		out = append(out, model.OpenDesignAccount{Name: label, ControlKey: key, WorkspaceID: ws})
	}
	return out
}
