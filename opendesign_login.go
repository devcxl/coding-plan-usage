package main

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/devcxl/coding-plan-usage/internal/config"
	"github.com/devcxl/coding-plan-usage/internal/model"
	"github.com/devcxl/coding-plan-usage/internal/providers"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// loginState is what the login dialog shows. Provider selects which flow
// the dialog belongs to (opendesign, commandcode, opencode).
type loginState struct {
	Provider      string
	Status        string // starting, waiting, keyinput, error, success
	ActivationURL string
	UserCode      string
	Error         string
}

// cancelLogin stops the polling goroutine, if any.
func (a *app) cancelLogin() {
	if a.loginCancel != nil {
		a.loginCancel()
		a.loginCancel = nil
	}
}

// startOpenDesignLogin runs the full device authorization flow in the
// background: request a code, open the browser, poll for approval, save the
// account and refresh. Everything the dialog needs arrives through signals.
func (a *app) startOpenDesignLogin() {
	if a.ctx == nil || a.closed {
		return
	}
	a.cancelLogin()
	c := a.ctx
	client := a.client
	ctx, cancel := context.WithCancel(context.Background())
	a.loginCancel = cancel
	a.login.Set(&loginState{Provider: "opendesign", Status: "starting"})
	a.loginOpen.Set(true)

	go func() {
		postState := func(st *loginState) {
			select {
			case <-a.closedCh:
				return
			default:
			}
			c.Post(func() {
				if a.closed || ctx.Err() != nil {
					return
				}
				a.login.Set(st)
			})
		}

		auth, err := client.StartOpenDesignDeviceAuth(ctx)
		if err != nil {
			if ctx.Err() == nil {
				postState(&loginState{Provider: "opendesign", Status: "error", Error: err.Error()})
			}
			return
		}
		waiting := &loginState{Provider: "opendesign", Status: "waiting", ActivationURL: auth.ActivationURL, UserCode: auth.UserCode}
		c.Post(func() {
			if a.closed || ctx.Err() != nil {
				return
			}
			a.login.Set(waiting)
			if auth.ActivationURL != "" {
				c.OpenURL(auth.ActivationURL)
			}
		})

		expires := auth.ExpiresAt
		if expires.IsZero() {
			expires = time.Now().Add(10 * time.Minute)
		}
		for {
			if !time.Now().Before(expires) {
				postState(&loginState{Provider: "opendesign", Status: "error", Error: "登录请求已过期，请重试"})
				return
			}
			timer := time.NewTimer(auth.Interval)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-a.closedCh:
				timer.Stop()
				return
			case <-timer.C:
			}
			res, err := client.PollOpenDesignDeviceAuth(ctx, auth.DeviceID, auth.DeviceSecret)
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				var terminal *providers.LoginTerminalError
				if errors.As(err, &terminal) {
					postState(&loginState{Provider: "opendesign", Status: "error", Error: terminal.Error()})
					return
				}
				continue // transient: keep waiting until expiry
			}
			if res.Pending || res.ControlKey == "" {
				continue
			}
			name := model.FirstNonEmpty(res.Email, res.UID, "OpenDesign")
			acc := model.OpenDesignAccount{Name: name, ControlKey: res.ControlKey}
			c.Post(func() {
				if a.closed || ctx.Err() != nil {
					return
				}
				if a.accountsPath != "" {
					if err := config.AddManagedOpenDesignAccount(a.accountsPath, acc); err != nil {
						a.login.Set(&loginState{Provider: "opendesign", Status: "error", Error: "保存账号失败：" + err.Error()})
						return
					}
				}
				a.loginCancel = nil
				a.loginOpen.Set(false)
				a.login.Set(&loginState{Provider: "opendesign", Status: "success"})
				c.Toast("已添加 OpenDesign 账号：" + name)
				a.Refresh()
			})
			return
		}
	}()
}

// loginDialog shows the in-app login modal for OpenDesign (device code),
// Command Code (browser callback) and OpenCode Go (API key entry).
func (a *app) loginDialog() {
	ui.Dialog(a.loginOpen, func(panel ui.Element) {
		panel.Label("添加账号")
		panel.Style(s.Width(370), s.Padding(22), s.Gap(14), s.Radius(16))
		ui.Dynamic(func() {
			st := a.login.Get()
			if st == nil {
				st = &loginState{Provider: "opendesign", Status: "starting"}
			}
			provider := st.Provider
			if provider == "" {
				provider = "opendesign"
			}
			title, subtitle := "登录 OpenDesign", "添加一个新的 OpenDesign 账号"
			switch provider {
			case "commandcode":
				title, subtitle = "登录 Command Code", "添加一个新的 Command Code 账号"
			case "opencode":
				title, subtitle = "添加 OpenCode Go", "粘贴 OpenCode Go 的 API Key"
			}
			brand, tint, initials := providerLook(provider)
			ui.Row().Style(rowStyle).Children(func() {
				ui.Box().Style(
					s.Width(36), s.Height(36), s.Radius(10),
					s.Background(tint), s.Align(s.Center), s.Justify(s.Center),
				).Children(func() {
					ui.Text(initials).Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(brand))
				})
				ui.Column().Style(s.Gap(2), s.Grow(1)).Children(func() {
					ui.Text(title).Style(s.FontSize(17), s.FontWeight(s.Bold))
					ui.Text(subtitle).Style(mutedStyle)
				})
			})
			switch st.Status {
			case "starting":
				ui.Text("正在准备登录…").Style(s.FontSize(12))
				ui.ProgressBar(-1.0).Style(s.Height(4)).Label("正在准备登录")
			case "waiting":
				instruction := "在浏览器打开的页面中确认下面的代码，批准后会自动完成登录。"
				if provider == "commandcode" {
					instruction = "在浏览器打开的页面中批准这台设备的登录，批准后会自动完成。"
				}
				ui.Text(instruction).Style(s.FontSize(12))
				if st.UserCode != "" {
					ui.Box().Style(
						s.Width(s.Fill), s.Padding(14), s.Radius(10),
						s.Background(noticeBg), s.Align(s.Center),
					).Children(func() {
						ui.Text(st.UserCode).Style(s.FontSize(26), s.FontWeight(s.Bold))
					})
				}
				ui.ProgressBar(-1.0).Style(s.Height(4)).Label("等待浏览器批准")
				ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center)).Children(func() {
					if st.ActivationURL != "" {
						ui.PrimaryButton("在浏览器中打开").OnClick(func() { ui.Current().OpenURL(st.ActivationURL) })
						ui.Button("复制链接").OnClick(func() { ui.Current().WriteClipboard(st.ActivationURL) })
					}
					ui.Spacer()
					ui.Button("取消").OnClick(func() { a.loginOpen.Set(false) })
				})
			case "keyinput":
				ui.Text("OpenCode Go 只使用 API Key，不需要账号登录。在 OpenCode Console 创建 Go API Key，然后粘贴到这里。").Style(s.FontSize(12))
				ui.TextInput(a.opencodeNameDraft).
					Label("账号名称").
					Placeholder("例如：个人 / 工作（可选）").
					Style(s.Width(s.Fill))
				keyInput := ui.TextInput(a.opencodeKeyDraft).Password(true)
				keyInput.
					Label("OpenCode Go API Key").
					Placeholder("粘贴 API Key").
					Style(s.Width(s.Fill))
				ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Button("打开 Console").OnClick(func() { ui.Current().OpenURL(openCodeConsoleURL) })
					ui.Spacer()
					ui.Button("取消").OnClick(func() { a.loginOpen.Set(false) })
					ui.PrimaryButton("保存").
						Disabled(func() bool { return strings.TrimSpace(a.opencodeKeyDraft.Get()) == "" }).
						OnClick(a.saveOpenCodeKeyLogin)
				})
			case "error":
				a.notice(st.Error, errorBg, s.Palette.Danger)
				ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Button("关闭").OnClick(func() { a.loginOpen.Set(false) })
					ui.Spacer()
					ui.PrimaryButton("重试").OnClick(a.retryLogin)
				})
			default:
				ui.Text("已添加账号").Style(s.FontSize(13), s.TextColor(s.Palette.Success))
			}
		})
	})
}
