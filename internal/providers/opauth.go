package providers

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
)

// DeviceAuth is a started OpenDesign device authorization, the same flow
// `vela login` and the magpie plugin use.
type DeviceAuth struct {
	DeviceID      string
	DeviceSecret  string
	UserCode      string
	ActivationURL string
	Interval      time.Duration
	ExpiresAt     time.Time
}

type DeviceTokenResult struct {
	Pending    bool
	ControlKey string
	RuntimeKey string
	Email      string
	UID        string
}

// LoginTerminalError ends the login instead of being retried.
type LoginTerminalError struct{ msg string }

func (e *LoginTerminalError) Error() string { return e.msg }

func (c *UsageClient) postJSON(ctx context.Context, path string, payload any) (int, []byte, error) {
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
func (c *UsageClient) StartOpenDesignDeviceAuth(ctx context.Context) (DeviceAuth, error) {
	host, _ := os.Hostname()
	host = strings.TrimSpace(host)
	if host == "" {
		return DeviceAuth{}, errors.New("无法获取本机主机名")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	status, body, err := c.postJSON(ctx, "/api/v1/cli/device-authorizations", map[string]string{
		"cliVersion": "1.0.0",
		"host":       host,
		"profile":    "prod",
	})
	if err != nil {
		return DeviceAuth{}, fmt.Errorf("无法连接 OpenDesign: %v", err)
	}
	if status < 200 || status >= 300 {
		return DeviceAuth{}, fmt.Errorf("创建登录请求失败 (HTTP %d)", status)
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
		return DeviceAuth{}, fmt.Errorf("OpenDesign 返回了无法识别的登录响应")
	}
	if strings.TrimSpace(r.DeviceID) == "" || strings.TrimSpace(r.DeviceSecret) == "" {
		return DeviceAuth{}, errors.New("OpenDesign 没有返回有效的设备授权")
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
	return DeviceAuth{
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
// return an *LoginTerminalError; transient failures return other errors so
// the caller can keep waiting.
func (c *UsageClient) PollOpenDesignDeviceAuth(ctx context.Context, deviceID, deviceSecret string) (DeviceTokenResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	status, body, err := c.postJSON(ctx, "/api/v1/cli/device-authorizations/"+url.PathEscape(deviceID)+"/token", map[string]string{
		"deviceSecret": deviceSecret,
	})
	if err != nil {
		return DeviceTokenResult{}, err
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
		out := DeviceTokenResult{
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
		return DeviceTokenResult{}, &LoginTerminalError{msg: "登录请求已过期或被拒绝，请重试"}
	}
	if status >= 200 && status < 300 {
		return DeviceTokenResult{Pending: true}, nil
	}
	return DeviceTokenResult{}, fmt.Errorf("OpenDesign 返回了错误 (HTTP %d)", status)
}
