// Package model defines the shared domain data and constants of the app.
// It imports only the standard library and sits at the bottom of the
// package dependency graph.
package model

import (
	"strings"
	"time"
)

// WindowUsage is one quota window of a coding plan, e.g. the 5-hour or
// weekly window. UsedPercent is how much of it has been spent (0-100+).
type WindowUsage struct {
	Name        string
	UsedPercent float64
	Display     string
	ResetsAt    time.Time
}

// AccountStatus is one account of a provider: its plan, quota windows and
// any error or hint to show on its row.
type AccountStatus struct {
	Label         string
	Plan          string
	Account       string
	Balance       string
	Windows       []WindowUsage
	Error         string
	Warning       string
	NotConfigured bool
	Hint          string
}

// ProviderStatus is what one provider card shows: one or more accounts.
type ProviderStatus struct {
	ID       string
	Name     string
	Accounts []AccountStatus
	Updated  time.Time
}

// OpenCodeAccount is one OpenCode Go credential.
type OpenCodeAccount struct {
	Name   string
	APIKey string
}

// OpenDesignAccount is one OpenDesign account (control key + optional
// workspace).
type OpenDesignAccount struct {
	Name        string
	ControlKey  string
	WorkspaceID string
}

// CommandCodeAccount is one Command Code credential.
type CommandCodeAccount struct {
	Name   string
	APIKey string
}

// Config holds the credentials this app uses. They come from the app's
// config file, environment variables and the tools' own sign-in files.
type Config struct {
	RefreshSeconds      int
	OpenCodeAccounts    []OpenCodeAccount
	OpenDesignAccounts  []OpenDesignAccount
	CommandCodeAccounts []CommandCodeAccount
}

// RefreshInterval returns the configured refresh period, defaulting to
// 5 minutes when unset.
func (c Config) RefreshInterval() time.Duration {
	if c.RefreshSeconds <= 0 {
		return 300 * time.Second
	}
	return time.Duration(c.RefreshSeconds) * time.Second
}

// ProviderDef is a provider's stable ID and display name, in the order the
// app shows its cards.
type ProviderDef struct {
	ID   string
	Name string
}

// ProviderDefs is the fixed card order shown by the app and the tray.
var ProviderDefs = []ProviderDef{
	{ID: "opencode", Name: "OpenCode Go"},
	{ID: "opendesign", Name: "OpenDesign"},
	{ID: "commandcode", Name: "Command Code"},
}

// FirstNonEmpty returns the first value that is non-empty after trimming.
func FirstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
