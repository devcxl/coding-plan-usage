package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/devcxl/coding-plan-usage/internal/model"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestLoadConfigMultiAccounts(t *testing.T) {
	home := t.TempDir()
	configDir := filepath.Join(home, ".config")
	dataDir := filepath.Join(home, ".local", "share")
	writeFile(t, filepath.Join(configDir, "coding-plan-usage", "config.json"), `{
		"refreshSeconds": 120,
		"opencode": [
			{"name": "个人", "apiKey": "oc-1"},
			{"name": "空条目", "apiKey": ""},
			{"label": "工作", "apiKey": "oc-2"}
		],
		"opendesign": [
			{"name": "工作区 A", "controlKey": "vela_ctrl_a", "workspaceId": "ws-a"},
			{"name": "工作区 B", "controlKey": "vela_ctrl_b"}
		],
		"commandcode": [
			{"name": "主号", "apiKey": "cc-1"}
		]
	}`)
	// Config accounts replace the tool sign-in files for those providers.
	writeFile(t, filepath.Join(dataDir, "opencode", "auth.json"), `{"opencode-go": {"type": "api", "key": "oc-auth"}}`)
	writeFile(t, filepath.Join(home, ".commandcode", "auth.json"), `{"apiKey": "cc-auth"}`)

	env := map[string]string{
		"OPENCODE_GO_API_KEY": "oc-1", // duplicate: not added twice
		"COMMANDCODE_API_KEY": "cc-env",
	}
	cfg := LoadCredentialConfig(home, configDir, dataDir, func(k string) string { return env[k] })
	if cfg.RefreshSeconds != 120 {
		t.Errorf("refresh = %d", cfg.RefreshSeconds)
	}
	if len(cfg.OpenCodeAccounts) != 2 || cfg.OpenCodeAccounts[0].Name != "个人" || cfg.OpenCodeAccounts[1].Name != "工作" {
		t.Errorf("opencode accounts = %+v", cfg.OpenCodeAccounts)
	}
	if len(cfg.OpenDesignAccounts) != 2 || cfg.OpenDesignAccounts[0].WorkspaceID != "ws-a" || cfg.OpenDesignAccounts[1].ControlKey != "vela_ctrl_b" {
		t.Errorf("opendesign accounts = %+v", cfg.OpenDesignAccounts)
	}
	// Env key is prepended as another account.
	if len(cfg.CommandCodeAccounts) != 2 || cfg.CommandCodeAccounts[0].APIKey != "cc-env" || cfg.CommandCodeAccounts[1].APIKey != "cc-1" {
		t.Errorf("commandcode accounts = %+v", cfg.CommandCodeAccounts)
	}
}

func TestLoadConfigLegacyObjectAndAutoDetect(t *testing.T) {
	home := t.TempDir()
	configDir := filepath.Join(home, ".config")
	dataDir := filepath.Join(home, ".local", "share")
	// Old single-object config format keeps working.
	writeFile(t, filepath.Join(configDir, "coding-plan-usage", "config.json"), `{
		"opencode": {"apiKey": "oc-config"},
		"opendesign": {"controlKey": "vela_ctrl_config", "workspaceId": "ws-config"}
	}`)
	writeFile(t, filepath.Join(home, ".commandcode", "auth.json"), `{"apiKey": "cc-auth"}`)
	writeFile(t, filepath.Join(home, ".amr", "config.json"), `{
		"profiles": {"prod": {"controlKey": "vela_ctrl_amr", "runtimeKey": "sk-amr-x", "user": {"email": "a@b.c"}}}
	}`)

	cfg := LoadCredentialConfig(home, configDir, dataDir, func(string) string { return "" })
	if len(cfg.OpenCodeAccounts) != 1 || cfg.OpenCodeAccounts[0].APIKey != "oc-config" {
		t.Errorf("opencode accounts = %+v", cfg.OpenCodeAccounts)
	}
	// OpenDesign config accounts and desktop-app profiles merge; the
	// configured account comes first.
	if len(cfg.OpenDesignAccounts) != 2 || cfg.OpenDesignAccounts[0].ControlKey != "vela_ctrl_config" || cfg.OpenDesignAccounts[0].WorkspaceID != "ws-config" {
		t.Errorf("opendesign accounts = %+v", cfg.OpenDesignAccounts)
	}
	if cfg.OpenDesignAccounts[1].ControlKey != "vela_ctrl_amr" || cfg.OpenDesignAccounts[1].Name != "a@b.c" {
		t.Errorf("auto opendesign account = %+v", cfg.OpenDesignAccounts[1])
	}
	if len(cfg.CommandCodeAccounts) != 1 || cfg.CommandCodeAccounts[0].APIKey != "cc-auth" {
		t.Errorf("commandcode accounts = %+v", cfg.CommandCodeAccounts)
	}
	if cfg.RefreshSeconds != 300 {
		t.Errorf("default refresh = %d", cfg.RefreshSeconds)
	}
}

func TestLoadConfigAutoDetectMultipleAccounts(t *testing.T) {
	home := t.TempDir()
	configDir := filepath.Join(home, ".config")
	dataDir := filepath.Join(home, ".local", "share")
	writeFile(t, filepath.Join(dataDir, "opencode", "auth.json"), `{
		"openai": {"type": "oauth", "key": "other"},
		"zz-opencode": {"type": "api", "key": "oc-generic"},
		"opencode-go": {"type": "api", "key": "oc-go"},
		"opencode-go-work": {"type": "api", "key": "oc-go-work"}
	}`)
	writeFile(t, filepath.Join(home, ".amr", "config.json"), `{
		"profiles": {
			"dev": {"controlKey": "vela_ctrl_dev", "user": {"email": "dev@example.com"}, "workspace": {"id": "ws-dev"}},
			"prod": {"controlKey": "vela_ctrl_prod", "user": {"email": "prod@example.com"}}
		}
	}`)
	env := map[string]string{"OPENDESIGN_WORKSPACE_ID": "ws-env"}
	cfg := LoadCredentialConfig(home, configDir, dataDir, func(k string) string { return env[k] })
	if len(cfg.OpenCodeAccounts) != 3 {
		t.Fatalf("opencode accounts = %+v", cfg.OpenCodeAccounts)
	}
	// Preferred order: exact opencode-go, other *go* name, then generic.
	if cfg.OpenCodeAccounts[0].APIKey != "oc-go" || cfg.OpenCodeAccounts[1].APIKey != "oc-go-work" || cfg.OpenCodeAccounts[2].APIKey != "oc-generic" {
		t.Errorf("opencode order = %+v", cfg.OpenCodeAccounts)
	}
	if len(cfg.OpenDesignAccounts) != 2 {
		t.Fatalf("opendesign accounts = %+v", cfg.OpenDesignAccounts)
	}
	if cfg.OpenDesignAccounts[0].ControlKey != "vela_ctrl_prod" || cfg.OpenDesignAccounts[0].Name != "prod@example.com" {
		t.Errorf("first opendesign = %+v", cfg.OpenDesignAccounts[0])
	}
	if cfg.OpenDesignAccounts[1].ControlKey != "vela_ctrl_dev" || cfg.OpenDesignAccounts[1].WorkspaceID != "ws-dev" {
		t.Errorf("second opendesign = %+v", cfg.OpenDesignAccounts[1])
	}
	// A workspace env var alone applies to the first auto-detected account.
	if cfg.OpenDesignAccounts[0].WorkspaceID != "ws-env" {
		t.Errorf("workspace = %q", cfg.OpenDesignAccounts[0].WorkspaceID)
	}
}

func TestLoadConfigEnvOnly(t *testing.T) {
	home := t.TempDir()
	env := map[string]string{
		"OPENCODE_GO_API_KEY":     "oc-env",
		"COMMANDCODE_API_KEY":     "cc-env",
		"OPENDESIGN_CONTROL_KEY":  "vela_ctrl_env",
		"OPENDESIGN_WORKSPACE_ID": "ws-env",
	}
	cfg := LoadCredentialConfig(home, filepath.Join(home, ".config"), filepath.Join(home, "data"), func(k string) string { return env[k] })
	if len(cfg.OpenCodeAccounts) != 1 || cfg.OpenCodeAccounts[0].APIKey != "oc-env" {
		t.Errorf("opencode = %+v", cfg.OpenCodeAccounts)
	}
	if len(cfg.CommandCodeAccounts) != 1 || cfg.CommandCodeAccounts[0].APIKey != "cc-env" {
		t.Errorf("commandcode = %+v", cfg.CommandCodeAccounts)
	}
	if len(cfg.OpenDesignAccounts) != 1 || cfg.OpenDesignAccounts[0].ControlKey != "vela_ctrl_env" || cfg.OpenDesignAccounts[0].WorkspaceID != "ws-env" {
		t.Errorf("opendesign = %+v", cfg.OpenDesignAccounts)
	}
}

func TestRefreshIntervalBounds(t *testing.T) {
	home := t.TempDir()
	configDir := filepath.Join(home, ".config")
	writeFile(t, filepath.Join(configDir, "coding-plan-usage", "config.json"), `{"refreshSeconds": 1}`)
	cfg := LoadCredentialConfig(home, configDir, filepath.Join(home, "data"), func(string) string { return "" })
	if cfg.RefreshSeconds != 30 {
		t.Errorf("clamped refresh = %d", cfg.RefreshSeconds)
	}
}

func TestConfigExampleIsValidAndEmpty(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, "config.json")
	raw, err := os.ReadFile("../../config.example.json")
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, string(raw))
	env := map[string]string{"CODING_PLAN_USAGE_CONFIG": path}
	cfg := LoadCredentialConfig(home, filepath.Join(home, ".config"), filepath.Join(home, "data"), func(k string) string { return env[k] })
	if len(cfg.OpenCodeAccounts)+len(cfg.OpenDesignAccounts)+len(cfg.CommandCodeAccounts) != 0 {
		t.Errorf("example template should have no filled accounts: %+v", cfg)
	}
}

func TestBadConfigFileFallsBack(t *testing.T) {
	home := t.TempDir()
	configDir := filepath.Join(home, ".config")
	writeFile(t, filepath.Join(configDir, "coding-plan-usage", "config.json"), `{not json`)
	writeFile(t, filepath.Join(home, ".commandcode", "auth.json"), `{"apiKey": "cc-auth"}`)
	cfg := LoadCredentialConfig(home, configDir, filepath.Join(home, "data"), func(string) string { return "" })
	if len(cfg.CommandCodeAccounts) != 1 || cfg.CommandCodeAccounts[0].APIKey != "cc-auth" {
		t.Errorf("fallback accounts = %+v", cfg.CommandCodeAccounts)
	}
}

func TestManagedOpenDesignAccountsMergeAndDedupe(t *testing.T) {
	home := t.TempDir()
	configDir := filepath.Join(home, ".config")
	dataDir := filepath.Join(home, ".local", "share")
	accountsPath := ManagedAccountsPath(configDir)
	if err := AddManagedOpenDesignAccount(accountsPath, model.OpenDesignAccount{Name: "new@example.com", ControlKey: "vela_ctrl_new"}); err != nil {
		t.Fatal(err)
	}
	// Adding the same control key updates its name instead of duplicating.
	if err := AddManagedOpenDesignAccount(accountsPath, model.OpenDesignAccount{Name: "renamed@example.com", ControlKey: "vela_ctrl_new"}); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(home, ".amr", "config.json"), `{
		"profiles": {
			"prod": {"controlKey": "vela_ctrl_amr", "user": {"email": "amr@example.com"}},
			"dup": {"controlKey": "vela_ctrl_new", "user": {"email": "dup@example.com"}}
		}
	}`)
	cfg := LoadCredentialConfig(home, configDir, dataDir, func(string) string { return "" })
	if len(cfg.OpenDesignAccounts) != 2 {
		t.Fatalf("opendesign accounts = %+v", cfg.OpenDesignAccounts)
	}
	if cfg.OpenDesignAccounts[0].ControlKey != "vela_ctrl_new" || cfg.OpenDesignAccounts[0].Name != "renamed@example.com" {
		t.Errorf("first account = %+v", cfg.OpenDesignAccounts[0])
	}
	if cfg.OpenDesignAccounts[1].ControlKey != "vela_ctrl_amr" || cfg.OpenDesignAccounts[1].Name != "amr@example.com" {
		t.Errorf("second account = %+v", cfg.OpenDesignAccounts[1])
	}
}
