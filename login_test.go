package main

import (
	"context"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/devcxl/coding-plan-usage/internal/config"
	"github.com/devcxl/coding-plan-usage/internal/model"
	"github.com/devcxl/coding-plan-usage/internal/providers"
	"github.com/egoist/mygo/ui"
)

func TestCommandCodeBrowserLoginFlow(t *testing.T) {
	a := newApp()
	a.cfg = func() model.Config { return model.Config{RefreshSeconds: 300} }
	a.fetch = func(context.Context, model.Config) []model.ProviderStatus {
		return sampleStatuses(time.Unix(1_000_000, 0))
	}
	// The Studio URL is only used to build the link; the local callback is real.
	a.client = &providers.UsageClient{HTTP: http.DefaultClient, CommandCodeStudio: "https://commandcode.ai"}
	accountsPath := config.ManagedAccountsPath(t.TempDir())
	a.accountsPath = accountsPath

	tt := ui.NewTester(a.view, 440, 900)
	if !tt.HasText("＋ 登录 Command Code 账号") {
		t.Fatalf("Command Code login button missing: %q", tt.Texts())
	}
	a.startCommandCodeLogin()
	tt.Frame()

	var activation string
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		opened := tt.OpenedURLs()
		if len(opened) > 0 && strings.Contains(opened[0], "/studio/auth/cli") {
			activation = opened[0]
			if st := a.login.Peek(); st != nil && st.Status == "waiting" {
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if activation == "" {
		t.Fatalf("activation URL not opened; state=%+v", a.login.Peek())
	}
	u, err := url.Parse(activation)
	if err != nil {
		t.Fatal(err)
	}
	callback := u.Query().Get("callback")
	state := u.Query().Get("state")
	if callback == "" || state == "" {
		t.Fatalf("activation query missing callback/state: %q", activation)
	}

	// Wrong state is refused and does not finish the login.
	badResp, err := http.PostForm(callback, url.Values{"state": {"wrong"}, "apiKey": {"cc-bad"}})
	if err != nil {
		t.Fatal(err)
	}
	badResp.Body.Close()
	if badResp.StatusCode != http.StatusOK {
		// It redirects to /callback/complete and follows it; either way it
		// must not have accepted the key.
	}
	if a.loginOpen.Peek() == false {
		t.Fatal("wrong state accepted the login")
	}
	if len(config.ReadManagedAccounts(accountsPath).CommandCode) != 0 {
		t.Fatal("wrong state saved an account")
	}

	// The real form POST from Studio completes the login.
	form := url.Values{"state": {state}, "apiKey": {"cc-new-key"}, "userName": {"工作号"}}
	resp, err := http.PostForm(callback, form)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if !a.loginOpen.Peek() {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if a.loginOpen.Peek() {
		t.Fatalf("Command Code login did not finish: %+v", a.login.Peek())
	}
	saved := config.ReadManagedAccounts(accountsPath).CommandCode
	if len(saved) != 1 || saved[0].APIKey != "cc-new-key" || saved[0].Name != "工作号" {
		t.Errorf("saved Command Code accounts = %+v", saved)
	}
	// The saved account is picked up by the credential loader.
	configDir := filepath.Dir(filepath.Dir(accountsPath))
	cfg := config.LoadCredentialConfig(t.TempDir(), configDir, t.TempDir(), func(string) string { return "" })
	if len(cfg.CommandCodeAccounts) != 1 || cfg.CommandCodeAccounts[0].APIKey != "cc-new-key" {
		t.Errorf("loaded accounts = %+v", cfg.CommandCodeAccounts)
	}
}

func TestCommandCodeLoginCallbackJSON(t *testing.T) {
	state := "state-1"
	results := make(chan ccLoginResult, 1)
	mux := newCommandCodeCallback(state, results)
	srv := &http.Server{Handler: mux}
	_ = srv
	// Call the handler directly through a recorder request.
	req := httptestRequestJSON(t, "/callback", `{"state":"state-1","apiKey":"k-1","userName":"json-user"}`)
	rec := newRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"success":true`) {
		t.Fatalf("response = %d %s", rec.Code, rec.Body.String())
	}
	select {
	case r := <-results:
		if r.APIKey != "k-1" || r.Name != "json-user" || r.Err != "" {
			t.Errorf("result = %+v", r)
		}
	default:
		t.Fatal("no result delivered")
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "https://commandcode.ai" {
		t.Errorf("CORS origin = %q", got)
	}
}

func TestOpenCodeKeyLoginDialog(t *testing.T) {
	a := newApp()
	a.cfg = func() model.Config { return model.Config{RefreshSeconds: 300} }
	a.fetch = func(context.Context, model.Config) []model.ProviderStatus {
		return sampleStatuses(time.Unix(1_000_000, 0))
	}
	accountsPath := config.ManagedAccountsPath(t.TempDir())
	a.accountsPath = accountsPath
	tt := ui.NewTester(a.view, 440, 900)
	if !tt.HasText("＋ 添加 OpenCode Go 账号") {
		t.Fatalf("OpenCode add button missing: %q", tt.Texts())
	}
	a.startOpenCodeKeyLogin()
	tt.Frame()
	for _, want := range []string{"添加 OpenCode Go", "OpenCode Go 只使用 API Key", "打开 Console", "保存", "取消"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in dialog texts %q", want, tt.Texts())
		}
	}
	a.opencodeNameDraft.Set("个人")
	a.opencodeKeyDraft.Set("sk-new-key")
	tt.Frame()
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	if a.loginOpen.Peek() {
		t.Error("dialog should close after saving")
	}
	saved := config.ReadManagedAccounts(accountsPath).OpenCode
	if len(saved) != 1 || saved[0].APIKey != "sk-new-key" || saved[0].Name != "个人" {
		t.Errorf("saved OpenCode accounts = %+v", saved)
	}
	if st := a.login.Peek(); st == nil || st.Status != "success" || st.Provider != "opencode" {
		t.Errorf("login state = %+v", st)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signal reads: %v", u)
	}
}
