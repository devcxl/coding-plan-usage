package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/devcxl/coding-plan-usage/internal/config"
	"github.com/devcxl/coding-plan-usage/internal/model"
	"github.com/devcxl/coding-plan-usage/internal/providers"
	"github.com/egoist/mygo/ui"
)

func TestOpenDesignDeviceAuthFlowAndDialog(t *testing.T) {
	var polls atomic.Int32
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/cli/device-authorizations":
			var req map[string]string
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req["profile"] != "prod" || req["host"] == "" {
				t.Errorf("device auth request = %v", req)
			}
			fmt.Fprintf(w, `{"deviceId":"dev-1","deviceSecret":"sec-1","userCode":"ABCDEF","activationUrl":"%s/activate?code=ABCDEF","pollIntervalSeconds":0.01,"expiresAt":"%s"}`,
				srv.URL, time.Now().Add(time.Minute).Format(time.RFC3339))
		case "/api/v1/cli/device-authorizations/dev-1/token":
			var req map[string]string
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req["deviceSecret"] != "sec-1" {
				t.Errorf("device secret = %v", req)
			}
			if polls.Add(1) == 1 {
				fmt.Fprint(w, `{"status":"pending"}`)
				return
			}
			fmt.Fprint(w, `{"user":{"email":"new@example.com","id":"u-1"},"controlKey":"vela_ctrl_new","runtimeKey":"sk-amr-x"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	a := newApp()
	a.cfg = func() model.Config { return model.Config{RefreshSeconds: 300} }
	a.fetch = func(context.Context, model.Config) []model.ProviderStatus {
		return sampleStatuses(time.Unix(1_000_000, 0))
	}
	a.client = &providers.UsageClient{HTTP: srv.Client(), OpenDesignBase: srv.URL}
	accountsPath := config.ManagedAccountsPath(t.TempDir())
	a.accountsPath = accountsPath

	tt := ui.NewTester(a.view, 440, 900)
	if !tt.HasText("＋ 登录 OpenDesign 账号") {
		t.Fatalf("login button missing: %q", tt.Texts())
	}
	a.startOpenDesignLogin()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if !a.loginOpen.Peek() {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if a.loginOpen.Peek() {
		st := a.login.Peek()
		t.Fatalf("login dialog stayed open: %+v", st)
	}
	if st := a.login.Peek(); st == nil || st.Status != "success" {
		t.Errorf("login state = %+v", st)
	}
	if polls.Load() < 2 {
		t.Errorf("polls = %d, want at least 2", polls.Load())
	}
	// Browser opening is requested automatically.
	opened := tt.OpenedURLs()
	if len(opened) == 0 || !strings.Contains(opened[0], "/activate?code=ABCDEF") {
		t.Errorf("opened URLs = %v", opened)
	}
	// The account was saved to accounts.json.
	mf := config.ReadManagedAccounts(accountsPath)
	if len(mf.OpenDesign) != 1 || mf.OpenDesign[0].ControlKey != "vela_ctrl_new" || mf.OpenDesign[0].Name != "new@example.com" {
		t.Errorf("saved accounts = %+v", mf.OpenDesign)
	}
}

func TestOpenDesignLoginErrorDialog(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/cli/device-authorizations":
			fmt.Fprintf(w, `{"deviceId":"dev-1","deviceSecret":"sec-1","userCode":"CODE","activationUrl":"https://open-design.ai/x","pollIntervalSeconds":0.01}`)
		case "/api/v1/cli/device-authorizations/dev-1/token":
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, `{"error":"invalid_device_secret"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	a := newApp()
	a.cfg = func() model.Config { return model.Config{RefreshSeconds: 300} }
	a.fetch = func(context.Context, model.Config) []model.ProviderStatus {
		return sampleStatuses(time.Unix(1_000_000, 0))
	}
	a.client = &providers.UsageClient{HTTP: srv.Client(), OpenDesignBase: srv.URL}
	tt := ui.NewTester(a.view, 440, 900)
	a.startOpenDesignLogin()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if st := a.login.Peek(); st != nil && st.Status == "error" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	tt.Frame()
	if st := a.login.Peek(); st == nil || st.Status != "error" {
		t.Fatalf("login state = %+v", st)
	}
	if !a.loginOpen.Peek() {
		t.Fatal("error dialog should stay open")
	}
	for _, want := range []string{"登录请求已过期或被拒绝，请重试", "重试", "关闭"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in dialog texts %q", want, tt.Texts())
		}
	}
	// Closing the dialog cancels and closes it; a new login can start again.
	if err := tt.Click("关闭"); err != nil {
		t.Fatal(err)
	}
	if a.loginOpen.Peek() {
		t.Error("dialog did not close")
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signal reads: %v", u)
	}
}

func TestOpenDesignDeviceAuthStartAndTransientPoll(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		switch r.URL.Path {
		case "/api/v1/cli/device-authorizations":
			fmt.Fprint(w, `{"deviceId":"d","deviceSecret":"s","userCode":"U","activationUrl":"https://x"}`)
		case "/api/v1/cli/device-authorizations/d/token":
			if calls == 2 {
				http.Error(w, "temporary", http.StatusBadGateway)
				return
			}
			fmt.Fprint(w, `{"status":"denied"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := &providers.UsageClient{HTTP: srv.Client(), OpenDesignBase: srv.URL}
	auth, err := c.StartOpenDesignDeviceAuth(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if auth.DeviceID != "d" || auth.DeviceSecret != "s" || auth.Interval != 2*time.Second {
		t.Errorf("auth = %+v", auth)
	}
	if _, err := c.PollOpenDesignDeviceAuth(context.Background(), "d", "s"); err == nil {
		t.Fatal("transient HTTP 502 should be a (retryable) error")
	}
	_, err = c.PollOpenDesignDeviceAuth(context.Background(), "d", "s")
	var term *providers.LoginTerminalError
	if err == nil || !strings.Contains(err.Error(), "过期或被拒绝") {
		t.Errorf("denied poll err = %v", err)
	}
	_ = term
}
