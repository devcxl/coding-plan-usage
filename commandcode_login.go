package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/devcxl/coding-plan-usage/internal/config"
	"github.com/devcxl/coding-plan-usage/internal/model"
	"github.com/devcxl/coding-plan-usage/internal/providers"
)

type ccLoginResult struct {
	APIKey string
	Name   string
	Err    string
}

func randomLoginState() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// newCommandCodeCallback serves the local redirect that Command Code
// Studio posts the new API key to (the same flow as `commandcode login`).
func newCommandCodeCallback(wantState string, resultCh chan<- ccLoginResult) *http.ServeMux {
	var mu sync.Mutex
	status := "waiting"
	errMsg := ""
	setStatus := func(st, msg string) {
		mu.Lock()
		status, errMsg = st, msg
		mu.Unlock()
	}
	page := func(ok bool, title, text string) string {
		mark := "✕"
		if ok {
			mark = "✓"
		}
		return `<!doctype html><meta charset="utf-8"><title>` + html.EscapeString(title) + `</title>
<style>body{font:15px system-ui,sans-serif;display:grid;place-items:center;min-height:90vh;margin:0;color:#222;background:#fafafa}
@media (prefers-color-scheme:dark){body{color:#eee;background:#161616}}main{text-align:center;max-width:28rem;padding:1rem}
.d{font-size:2rem}</style>
<main><div class="d">` + mark + `</div><h1>` + html.EscapeString(title) + `</h1><p>` + html.EscapeString(text) + `</p></main>`
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/callback/complete", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		st, msg := status, errMsg
		mu.Unlock()
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if st == "done" {
			_, _ = io.WriteString(w, page(true, "You're signed in", "Command Code is signed in. You can close this tab."))
		} else {
			_, _ = io.WriteString(w, page(false, "Sign-in didn't finish", model.FirstNonEmpty(msg, "Start it again.")))
		}
	})
	mux.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
		origin := "https://commandcode.ai"
		if o := r.Header.Get("Origin"); o == "https://commandcode.ai" || o == "https://staging.commandcode.ai" {
			origin = o
		}
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		if r.Header.Get("Access-Control-Request-Private-Network") == "true" {
			w.Header().Set("Access-Control-Allow-Private-Network", "true")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		raw, _ := io.ReadAll(io.LimitReader(r.Body, 10_000))
		isJSON := strings.HasPrefix(strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type"))), "application/json")
		var got map[string]any
		if isJSON {
			_ = json.Unmarshal(raw, &got)
		} else {
			vals, _ := url.ParseQuery(string(raw))
			got = make(map[string]any, len(vals))
			for k, v := range vals {
				if len(v) > 0 {
					got[k] = v[0]
				}
			}
		}
		str := func(k string) string {
			if v, ok := got[k]; ok {
				return strings.TrimSpace(fmt.Sprint(v))
			}
			return ""
		}
		gotState := str("state")
		answer := func(ok bool, msg string) {
			if isJSON {
				if ok {
					w.Header().Set("Content-Type", "application/json")
					_, _ = io.WriteString(w, `{"success":true}`)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadRequest)
				b, _ := json.Marshal(map[string]any{"success": false, "error": msg})
				_, _ = w.Write(b)
				return
			}
			w.Header().Set("Cache-Control", "no-store")
			http.Redirect(w, r, "/callback/complete?state="+url.QueryEscape(gotState), http.StatusSeeOther)
		}
		if gotState != wantState {
			setStatus("failed", "This link isn't from this sign-in")
			answer(false, "This link isn't from this sign-in. Start it again.")
			return
		}
		if e := str("error"); e != "" {
			msg := str("error_description")
			if e == "access_denied" {
				msg = "the sign-in was denied"
			} else if msg == "" {
				msg = e
			}
			setStatus("failed", msg)
			select {
			case resultCh <- ccLoginResult{Err: msg}:
			default:
			}
			answer(false, msg)
			return
		}
		apiKey := str("apiKey")
		if apiKey == "" {
			setStatus("failed", "Command Code sent back no key")
			answer(false, "Command Code sent back no key")
			return
		}
		name := model.FirstNonEmpty(str("userName"), str("userId"), "Command Code")
		setStatus("done", "")
		select {
		case resultCh <- ccLoginResult{APIKey: apiKey, Name: name}:
		default:
		}
		answer(true, "")
	})
	return mux
}

// startCommandCodeLogin runs Command Code's browser sign-in in the app: a
// local callback server receives the approved API key, which is saved to
// accounts.json and refreshed.
func (a *app) startCommandCodeLogin() {
	if a.ctx == nil || a.closed {
		return
	}
	a.cancelLogin()
	c := a.ctx
	client := a.client
	studio := strings.TrimRight(client.CommandCodeStudio, "/")
	if studio == "" {
		studio = providers.DefaultCommandCodeStudio
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.loginCancel = cancel
	a.login.Set(&loginState{Provider: "commandcode", Status: "starting"})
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
		state, err := randomLoginState()
		if err != nil {
			postState(&loginState{Provider: "commandcode", Status: "error", Error: "无法生成本地登录状态"})
			return
		}
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			postState(&loginState{Provider: "commandcode", Status: "error", Error: "无法启动本地登录服务：" + err.Error()})
			return
		}
		resultCh := make(chan ccLoginResult, 1)
		mux := newCommandCodeCallback(state, resultCh)
		server := &http.Server{Handler: mux}
		defer server.Close()
		go func() { _ = server.Serve(ln) }()

		port := ln.Addr().(*net.TCPAddr).Port
		q := url.Values{
			"callback": {fmt.Sprintf("http://127.0.0.1:%d/callback", port)},
			"state":    {state},
			"mode":     {"redirect"},
		}
		authURL := studio + "/studio/auth/cli?" + q.Encode()
		waiting := &loginState{Provider: "commandcode", Status: "waiting", ActivationURL: authURL}
		c.Post(func() {
			if a.closed || ctx.Err() != nil {
				return
			}
			a.login.Set(waiting)
			c.OpenURL(authURL)
		})

		timeout := time.NewTimer(10 * time.Minute)
		defer timeout.Stop()
		select {
		case <-ctx.Done():
			return
		case <-a.closedCh:
			return
		case <-timeout.C:
			postState(&loginState{Provider: "commandcode", Status: "error", Error: "登录超时，请重试"})
			return
		case res := <-resultCh:
			if res.Err != "" {
				postState(&loginState{Provider: "commandcode", Status: "error", Error: res.Err})
				return
			}
			acc := model.CommandCodeAccount{Name: res.Name, APIKey: res.APIKey}
			c.Post(func() {
				if a.closed || ctx.Err() != nil {
					return
				}
				if a.accountsPath != "" {
					if err := config.AddManagedCommandCodeAccount(a.accountsPath, acc); err != nil {
						a.login.Set(&loginState{Provider: "commandcode", Status: "error", Error: "保存账号失败：" + err.Error()})
						return
					}
				}
				a.loginCancel = nil
				a.loginOpen.Set(false)
				a.login.Set(&loginState{Provider: "commandcode", Status: "success"})
				c.Toast("已添加 Command Code 账号：" + res.Name)
				a.Refresh()
			})
			// Keep the callback server up a little for the browser's
			// /callback/complete page.
			select {
			case <-time.After(5 * time.Second):
			case <-ctx.Done():
			}
			return
		}
	}()
}
