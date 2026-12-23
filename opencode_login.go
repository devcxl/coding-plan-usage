package main

import (
	"strings"

	"github.com/devcxl/coding-plan-usage/internal/config"
	"github.com/devcxl/coding-plan-usage/internal/model"
)

const openCodeConsoleURL = "https://opencode.ai/console"

// startOpenCodeKeyLogin opens the in-app dialog for adding an OpenCode Go
// API key. OpenCode Go has no OAuth login of its own: its usage API takes
// an API key created in the OpenCode Console.
func (a *app) startOpenCodeKeyLogin() {
	if a.ctx == nil || a.closed {
		return
	}
	a.cancelLogin()
	a.opencodeKeyDraft.Set("")
	a.opencodeNameDraft.Set("")
	a.login.Set(&loginState{Provider: "opencode", Status: "keyinput"})
	a.loginOpen.Set(true)
}

// saveOpenCodeKeyLogin validates the pasted key enough to be non-empty,
// saves it to accounts.json and refreshes.
func (a *app) saveOpenCodeKeyLogin() {
	if a.ctx == nil || a.closed {
		return
	}
	key := strings.TrimSpace(a.opencodeKeyDraft.Peek())
	if key == "" {
		return
	}
	name := strings.TrimSpace(a.opencodeNameDraft.Peek())
	if a.accountsPath != "" {
		if err := config.AddManagedOpenCodeAccount(a.accountsPath, model.OpenCodeAccount{Name: name, APIKey: key}); err != nil {
			a.login.Set(&loginState{Provider: "opencode", Status: "error", Error: "保存账号失败：" + err.Error()})
			return
		}
	}
	a.opencodeKeyDraft.Set("")
	a.opencodeNameDraft.Set("")
	a.loginCancel = nil
	a.loginOpen.Set(false)
	a.login.Set(&loginState{Provider: "opencode", Status: "success"})
	label := name
	if label == "" {
		label = "OpenCode Go"
	}
	a.ctx.Toast("已添加 OpenCode Go 账号：" + label)
	a.Refresh()
}

// retryLogin restarts the flow the dialog was showing.
func (a *app) retryLogin() {
	provider := ""
	if st := a.login.Peek(); st != nil {
		provider = st.Provider
	}
	switch provider {
	case "commandcode":
		a.startCommandCodeLogin()
	case "opencode":
		a.startOpenCodeKeyLogin()
	default:
		a.startOpenDesignLogin()
	}
}
