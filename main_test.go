package main

import (
	"bytes"
	"context"
	"image/png"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/devcxl/coding-plan-usage/internal/config"
	"github.com/devcxl/coding-plan-usage/internal/model"
	"github.com/egoist/mygo/ui"
)

func sampleStatuses(at time.Time) []model.ProviderStatus {
	return []model.ProviderStatus{
		{
			ID: "opencode", Name: "OpenCode Go",
			Accounts: []model.AccountStatus{{
				Plan: "Go",
				Windows: []model.WindowUsage{
					{Name: "5 小时", UsedPercent: 32, ResetsAt: at.Add(2*time.Hour + 30*time.Minute)},
					{Name: "每周", UsedPercent: 45.5, ResetsAt: at.Add(50 * time.Hour)},
					{Name: "每月", UsedPercent: 12},
				},
			}},
		},
		{
			ID: "opendesign", Name: "OpenDesign",
			Accounts: []model.AccountStatus{{
				Plan: "Design Plan Pro", Balance: "$12.50",
				Windows: []model.WindowUsage{
					{Name: "5 小时", UsedPercent: 20, Display: "$1.00 / $5.00", ResetsAt: at.Add(4 * time.Hour)},
					{Name: "7 天", UsedPercent: 50, Display: "$15.00 / $30.00"},
				},
			}},
		},
		{
			ID: "commandcode", Name: "Command Code",
			Accounts: []model.AccountStatus{{
				Plan: "GOAT",
				Windows: []model.WindowUsage{
					{Name: "5 小时", UsedPercent: 14.3},
					{Name: "Credits", UsedPercent: 0.3, Display: "0.20 / 70 credits"},
				},
			}},
		},
	}
}

func TestDashboardView(t *testing.T) {
	a := newApp()
	a.cfg = func() model.Config { return model.Config{RefreshSeconds: 300} }
	at := time.Unix(1_000_000, 0)
	a.apply(sampleStatuses(at), at)

	tt := ui.NewTester(a.view, 440, 680)
	for _, want := range []string{
		"Coding Plan Usage", "OpenCode Go", "OpenDesign", "Command Code",
		"GOAT", "Design Plan Pro", "32%", "45.5%", "14.3%",
		"$1.00 / $5.00", "0.20 / 70 credits", "$12.50",
		"2 小时 30 分钟后重置", "2 天 2 小时后重置",
	} {
		if !tt.HasText(want) {
			t.Errorf("missing text %q in %q", want, tt.Texts())
		}
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signal reads: %v", u)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Errorf("static effects: %v", se)
	}

	// A clock tick updates the countdown binding in place.
	a.now.Set(at.Add(time.Hour))
	tt.Frame()
	if !tt.HasText("1 小时 30 分钟后重置") {
		t.Errorf("countdown did not update: %q", tt.Texts())
	}
}

func TestDashboardErrorAndUnconfigured(t *testing.T) {
	a := newApp()
	at := time.Unix(1_000_000, 0)
	a.apply([]model.ProviderStatus{
		{ID: "opencode", Name: "OpenCode Go", Accounts: []model.AccountStatus{{NotConfigured: true, Hint: "未配置 API Key"}}},
		{ID: "opendesign", Name: "OpenDesign", Accounts: []model.AccountStatus{{Error: "OpenDesign 登录已失效，请重新登录 (HTTP 401)"}}},
		{ID: "commandcode", Name: "Command Code", Accounts: []model.AccountStatus{{Plan: "Pro", Warning: "部分数据读取失败", Balance: "$4.00"}}},
	}, at)
	tt := ui.NewTester(a.view, 440, 680)
	for _, want := range []string{"未配置 API Key", "OpenDesign 登录已失效", "部分数据读取失败", "$4.00", "异常"} {
		if !tt.HasText(want) {
			t.Errorf("missing text %q in %q", want, tt.Texts())
		}
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signal reads: %v", u)
	}
}

func TestRefreshButtonLoadsNewData(t *testing.T) {
	a := newApp()
	a.cfg = func() model.Config { return model.Config{RefreshSeconds: 300} }
	at := time.Unix(1_000_000, 0)
	initial := sampleStatuses(at)
	a.apply(initial, at)

	updated := sampleStatuses(at)
	updated[0].Accounts[0].Windows[0].UsedPercent = 77
	done := make(chan struct{})
	a.fetch = func(context.Context, model.Config) []model.ProviderStatus {
		close(done)
		return updated
	}

	tt := ui.NewTester(a.view, 440, 680)
	if err := tt.Click("刷新"); err != nil {
		t.Fatal(err)
	}
	<-done
	tt.Frame()
	if !tt.HasText("77%") {
		t.Errorf("updated percent not shown: %q", tt.Texts())
	}
	if a.loading.Peek() {
		t.Error("loading stayed true after refresh")
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signal reads: %v", u)
	}
}

func TestTooltipAndTrayIcon(t *testing.T) {
	at := time.Unix(1_000_000, 0)
	statuses := sampleStatuses(at)
	statuses[1].Accounts[0] = model.AccountStatus{Error: "boom"}
	tip := tooltipText(statuses)
	if !strings.Contains(tip, "OpenCode Go 45.5%") || !strings.Contains(tip, "Command Code 14.3%") || !strings.Contains(tip, "OpenDesign —") {
		t.Errorf("tooltip = %q", tip)
	}
	for _, template := range []bool{false, true} {
		raw := drawTrayIcon(statuses, template)
		img, err := png.Decode(bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("tray icon is not a PNG: %v", err)
		}
		if img.Bounds().Dx() != 32 || img.Bounds().Dy() != 32 {
			t.Errorf("icon size = %v", img.Bounds())
		}
	}
}

func TestDashboardMultipleAccounts(t *testing.T) {
	a := newApp()
	at := time.Unix(1_000_000, 0)
	a.apply([]model.ProviderStatus{
		{
			ID: "opencode", Name: "OpenCode Go",
			Accounts: []model.AccountStatus{
				{Label: "个人", Plan: "Go", Windows: []model.WindowUsage{{Name: "5 小时", UsedPercent: 20, ResetsAt: at.Add(time.Hour)}}},
				{Label: "工作", Plan: "Go", Windows: []model.WindowUsage{{Name: "5 小时", UsedPercent: 81, ResetsAt: at.Add(time.Hour)}}},
			},
		},
		{
			ID: "opendesign", Name: "OpenDesign",
			Accounts: []model.AccountStatus{
				{Label: "工作区 A", Plan: "Design Plan Pro", Balance: "$1.00", Windows: []model.WindowUsage{{Name: "5 小时", UsedPercent: 25, ResetsAt: at.Add(time.Hour)}}},
				{Label: "工作区 B", Plan: "Design Plan Pro", Balance: "$2.00", Windows: []model.WindowUsage{{Name: "5 小时", UsedPercent: 75, ResetsAt: at.Add(time.Hour)}}},
			},
		},
		{
			ID: "commandcode", Name: "Command Code",
			Accounts: []model.AccountStatus{
				{Label: "主号", Plan: "GOAT", Windows: []model.WindowUsage{{Name: "5 小时", UsedPercent: 10, ResetsAt: at.Add(time.Hour)}}},
				{Label: "小号", Plan: "Go", Error: "API Key 无效或已过期 (HTTP 401)"},
			},
		},
	}, at)

	tt := ui.NewTester(a.view, 440, 900)
	for _, want := range []string{
		"2 个账号", "个人", "工作", "20%", "81%",
		"工作区 A", "工作区 B", "25%", "75%", "$1.00", "$2.00",
		"主号", "小号", "10%", "API Key 无效或已过期",
	} {
		if !tt.HasText(want) {
			t.Errorf("missing text %q in %q", want, tt.Texts())
		}
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signal reads: %v", u)
	}
	tip := tooltipText(a.orderedStatuses())
	if !strings.Contains(tip, "OpenCode Go 81%") || !strings.Contains(tip, "OpenDesign 75%") || !strings.Contains(tip, "Command Code 10%") {
		t.Errorf("tooltip = %q", tip)
	}
}

func TestCollapseProviderAndPersist(t *testing.T) {
	a := newApp()
	a.cfg = func() model.Config { return model.Config{RefreshSeconds: 300} }
	at := time.Unix(1_000_000, 0)
	a.apply(sampleStatuses(at), at)
	statePath := filepath.Join(t.TempDir(), "ui-state.json")
	a.enablePersistence(statePath)

	tt := ui.NewTester(a.view, 440, 900)
	if err := tt.Click("OpenCode Go"); err != nil {
		t.Fatal(err)
	}
	if !a.collapsed["opencode"].Peek() {
		t.Fatal("opencode should be collapsed after clicking its header")
	}
	if tt.HasText("32%") || tt.HasText("2 小时 30 分钟后重置") {
		t.Errorf("collapsed card still shows its window rows: %q", tt.Texts())
	}
	// The header summary and the other cards stay visible.
	if !tt.HasText("45.5%") || !tt.HasText("OpenDesign") || !tt.HasText("$1.00 / $5.00") {
		t.Errorf("collapsed card hid too much: %q", tt.Texts())
	}
	saved := config.LoadSavedUIState(statePath)
	if !saved["opencode"] || saved["opendesign"] {
		t.Errorf("saved state = %+v", saved)
	}

	// A new app restores the collapsed card from disk.
	a2 := newApp()
	a2.enablePersistence(statePath)
	if !a2.collapsed["opencode"].Peek() || a2.collapsed["opendesign"].Peek() {
		t.Errorf("restored state = opencode:%v opendesign:%v", a2.collapsed["opencode"].Peek(), a2.collapsed["opendesign"].Peek())
	}

	// Clicking the header again expands it.
	if err := tt.Click("OpenCode Go"); err != nil {
		t.Fatal(err)
	}
	if a.collapsed["opencode"].Peek() || !tt.HasText("32%") {
		t.Errorf("card did not expand again: %q", tt.Texts())
	}
	if config.LoadSavedUIState(statePath)["opencode"] {
		t.Error("expanded state was not persisted")
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signal reads: %v", u)
	}
}
