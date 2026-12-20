package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// odDeviceAuth is a started OpenDesign device authorization, the same flow
// `vela login` and the magpie plugin use.
type odDeviceAuth struct {
	DeviceID      string
	DeviceSecret  string
	UserCode      string
	ActivationURL string
	Interval      time.Duration
	ExpiresAt     time.Time
}

type odDeviceTokenResult struct {
	Pending    bool
	ControlKey string
	RuntimeKey string
	Email      string
	UID        string
}

// odLoginTerminalError ends the login instead of being retried.
type odLoginTerminalError struct{ msg string }

func (e *odLoginTerminalError) Error() string { return e.msg }

func (c *UsageClient) odPost(ctx context.Context, path string, payload any) (int, []byte, error) {
	b, err := json.Marshal(payload)
	if err != nil {
		return 0, nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.OpenDesignBase, "/")+path, bytes.NewReader(b))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "coding-plan-usage")
	client := c.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, body, nil
}

// StartOpenDesignDeviceAuth asks the control plane for a device code and
// the activation page the user approves in a browser.
func (c *UsageClient) StartOpenDesignDeviceAuth(ctx context.Context) (odDeviceAuth, error) {
	host, _ := os.Hostname()
	host = strings.TrimSpace(host)
	if host == "" {
		return odDeviceAuth{}, errors.New("无法获取本机主机名")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	status, body, err := c.odPost(ctx, "/api/v1/cli/device-authorizations", map[string]string{
		"cliVersion": "1.0.0",
		"host":       host,
		"profile":    "prod",
	})
	if err != nil {
		return odDeviceAuth{}, fmt.Errorf("无法连接 OpenDesign: %v", err)
	}
	if status < 200 || status >= 300 {
		return odDeviceAuth{}, fmt.Errorf("创建登录请求失败 (HTTP %d)", status)
	}
	var r struct {
		DeviceID            string     `json:"deviceId"`
		DeviceSecret        string     `json:"deviceSecret"`
		UserCode            string     `json:"userCode"`
		ActivationURL       string     `json:"activationUrl"`
		PollIntervalSeconds *flexFloat `json:"pollIntervalSeconds"`
		ExpiresAt           string     `json:"expiresAt"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return odDeviceAuth{}, fmt.Errorf("OpenDesign 返回了无法识别的登录响应")
	}
	if strings.TrimSpace(r.DeviceID) == "" || strings.TrimSpace(r.DeviceSecret) == "" {
		return odDeviceAuth{}, errors.New("OpenDesign 没有返回有效的设备授权")
	}
	interval := 2 * time.Second
	if r.PollIntervalSeconds != nil && *r.PollIntervalSeconds > 0 {
		interval = time.Duration(float64(*r.PollIntervalSeconds) * float64(time.Second))
	}
	if interval < 200*time.Millisecond {
		interval = 200 * time.Millisecond
	}
	var expires time.Time
	if t, err := time.Parse(time.RFC3339Nano, r.ExpiresAt); err == nil {
		expires = t
	}
	return odDeviceAuth{
		DeviceID:      r.DeviceID,
		DeviceSecret:  r.DeviceSecret,
		UserCode:      r.UserCode,
		ActivationURL: r.ActivationURL,
		Interval:      interval,
		ExpiresAt:     expires,
	}, nil
}

// PollOpenDesignDeviceAuth asks once whether the browser approval finished.
// A pending answer returns Pending: true and no error; terminal refusals
// return an *odLoginTerminalError; transient failures return other errors so
// the caller can keep waiting.
func (c *UsageClient) PollOpenDesignDeviceAuth(ctx context.Context, deviceID, deviceSecret string) (odDeviceTokenResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	status, body, err := c.odPost(ctx, "/api/v1/cli/device-authorizations/"+url.PathEscape(deviceID)+"/token", map[string]string{
		"deviceSecret": deviceSecret,
	})
	if err != nil {
		return odDeviceTokenResult{}, err
	}
	var r struct {
		User *struct {
			Email string `json:"email"`
			ID    string `json:"id"`
		} `json:"user"`
		ControlKey string `json:"controlKey"`
		RuntimeKey string `json:"runtimeKey"`
		Status     string `json:"status"`
		Error      string `json:"error"`
	}
	_ = json.Unmarshal(body, &r)
	if status >= 200 && status < 300 && strings.TrimSpace(r.ControlKey) != "" {
		out := odDeviceTokenResult{
			ControlKey: strings.TrimSpace(r.ControlKey),
			RuntimeKey: strings.TrimSpace(r.RuntimeKey),
		}
		if r.User != nil {
			out.Email = strings.TrimSpace(r.User.Email)
			out.UID = strings.TrimSpace(r.User.ID)
		}
		return out, nil
	}
	st := strings.ToLower(strings.TrimSpace(r.Status))
	terminalStatus := st == "expired" || st == "canceled" || st == "cancelled" || st == "denied" || st == "rejected"
	if status == http.StatusUnauthorized || status == http.StatusNotFound || terminalStatus || strings.Contains(strings.ToLower(r.Error), "invalid_device_secret") {
		return odDeviceTokenResult{}, &odLoginTerminalError{msg: "登录请求已过期或被拒绝，请重试"}
	}
	if status >= 200 && status < 300 {
		return odDeviceTokenResult{Pending: true}, nil
	}
	return odDeviceTokenResult{}, fmt.Errorf("OpenDesign 返回了错误 (HTTP %d)", status)
}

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
				var terminal *odLoginTerminalError
				if errors.As(err, &terminal) {
					postState(&loginState{Provider: "opendesign", Status: "error", Error: terminal.Error()})
					return
				}
				continue // transient: keep waiting until expiry
			}
			if res.Pending || res.ControlKey == "" {
				continue
			}
			name := firstNonEmpty(res.Email, res.UID, "OpenDesign")
			acc := OpenDesignAccount{Name: name, ControlKey: res.ControlKey}
			c.Post(func() {
				if a.closed || ctx.Err() != nil {
					return
				}
				if a.accountsPath != "" {
					if err := addManagedOpenDesignAccount(a.accountsPath, acc); err != nil {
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
