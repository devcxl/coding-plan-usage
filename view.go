package main

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	pageStyle = s.Of(
		s.Width(s.Fill), s.Height(s.Fill), s.Padding(16), s.Gap(12),
		s.Background(s.Palette.Background),
	)
	headerStyle = s.Of(s.Width(s.Fill), s.Direction(s.Horizontal), s.Gap(12), s.Align(s.Center))
	titleStyle  = s.Of(s.FontSize(19), s.FontWeight(s.Bold))
	mutedStyle  = s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
	smallStyle  = s.Of(s.FontSize(12))
	cardStyle   = s.Of(
		s.Width(s.Fill), s.Padding(14), s.Gap(8), s.Radius(10),
		s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
	)
	windowStyle = s.Of(s.Width(s.Fill), s.Gap(4))
	rowStyle    = s.Of(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center))
	boldStyle   = s.Of(s.FontSize(13), s.FontWeight(s.Bold))
	subhead     = s.Of(s.FontSize(13), s.FontWeight(s.Medium))
	errorStyle  = s.Of(s.FontSize(12), s.TextColor(s.Palette.Danger), s.Width(s.Fill))
	warnStyle   = s.Of(s.FontSize(12), s.TextColor(s.Palette.Warning), s.Width(s.Fill))
	hintStyle   = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Width(s.Fill))
)

// view makes the dashboard. It runs once; the cards follow their provider
// signals, and the clock signal only updates the reset countdowns.
func (a *app) view() {
	c := ui.Current()
	a.ctx = c
	ui.OnCleanup(a.stopTimers)
	ui.Shortcut(ui.Cmd, ui.KeyR, a.Refresh)
	// The real app starts fetching and its timers once the view is mounted.
	ui.Watch(func() bool {
		n := a.startKey.Get()
		return a.autoStart && n == 1
	}, func(start, _ bool) {
		if start {
			a.Start()
		}
	})

	ui.Column().Style(pageStyle).Children(func() {
		ui.Row().Style(headerStyle).Children(func() {
			ui.Column().Style(s.Gap(2), s.Grow(1)).Children(func() {
				ui.Text("Coding Plan Usage").Style(titleStyle)
				ui.Text(func() string {
					if a.loading.Get() {
						return "正在读取用量…"
					}
					t := a.updated.Get()
					if t.IsZero() {
						return "等待首次刷新"
					}
					return "更新于 " + t.Format("15:04:05")
				}).Style(mutedStyle)
			})
			ui.Button(func() string {
				if a.loading.Get() {
					return "刷新中…"
				}
				return "刷新"
			}).Disabled(func() bool { return a.loading.Get() }).OnClick(a.Refresh)
		})

		ui.ScrollView().Style(s.Grow(1)).Children(func() {
			for _, def := range a.providers {
				sig := a.status[def.ID]
				ui.Dynamic(func() {
					if p := sig.Get(); p != nil {
						a.providerCard(*p)
					}
				})
			}
		})

		ui.Text("点击托盘图标显示/隐藏窗口 · 右键可刷新或退出").Style(mutedStyle)
	})
}

// providerCard draws one provider's card: a header and one section per
// account (several accounts get a labelled row and a divider).
func (a *app) providerCard(ps ProviderStatus) {
	multi := len(ps.Accounts) > 1
	ui.Column().Style(cardStyle).Children(func() {
		ui.Row().Style(rowStyle).Children(func() {
			ui.Text(ps.Name).Style(s.Of(s.FontSize(15), s.FontWeight(s.Bold), s.Grow(1)))
			switch {
			case multi:
				ui.Badge(fmt.Sprintf("%d 个账号", len(ps.Accounts)))
			case len(ps.Accounts) == 1 && ps.Accounts[0].Plan != "":
				ui.Badge(ps.Accounts[0].Plan)
			}
		})
		if len(ps.Accounts) == 0 {
			ui.Text("暂无用量数据").Style(mutedStyle)
			return
		}
		for i, acc := range ps.Accounts {
			acc := acc
			if multi {
				if i > 0 {
					ui.Divider()
				}
				ui.Row().Style(rowStyle).Children(func() {
					label := acc.Label
					if label == "" {
						label = fmt.Sprintf("账号 %d", i+1)
					}
					ui.Text(label).Style(s.Of(subhead, s.Grow(1)))
					if acc.Plan != "" {
						ui.Badge(acc.Plan)
					}
				})
				if acc.Account != "" {
					ui.Text(acc.Account).Style(mutedStyle)
				}
			} else {
				if acc.Label != "" {
					ui.Text(acc.Label).Style(mutedStyle)
				}
				if acc.Account != "" {
					ui.Text(acc.Account).Style(mutedStyle)
				}
			}
			a.accountBody(acc)
		}
	})
}

// accountBody draws one account's quota windows, balance and messages.
func (a *app) accountBody(acc AccountStatus) {
	if acc.NotConfigured {
		ui.Text(acc.Hint).Style(hintStyle)
		return
	}
	if acc.Error != "" {
		ui.Text(acc.Error).Style(errorStyle)
	}
	if acc.Warning != "" {
		ui.Text(acc.Warning).Style(warnStyle)
	}
	for _, w := range acc.Windows {
		w := w
		ui.Column().Style(windowStyle).Children(func() {
			ui.Row().Style(rowStyle).Children(func() {
				ui.Text(w.Name).Style(s.Of(subhead, s.Grow(1)))
				if w.Display != "" {
					ui.Text(w.Display).Style(mutedStyle)
				}
				ui.Text(percentText(w.UsedPercent)).Style(boldStyle)
			})
			ui.Meter(w.UsedPercent, 0, 100, &ui.MeterLevels{Warning: 75, Critical: 90}).
				Style(s.Height(6), s.Radius(3)).
				Label(w.Name)
			if !w.ResetsAt.IsZero() {
				ui.Text(func() string {
					return resetText(a.now.Get(), w.ResetsAt)
				}).Style(mutedStyle)
			}
		})
	}
	if acc.Balance != "" {
		ui.Row().Style(rowStyle).Children(func() {
			ui.Text("余额").Style(s.Of(mutedStyle, s.Grow(1)))
			ui.Text(acc.Balance).Style(smallStyle)
		})
	}
	if acc.Error == "" && acc.Warning == "" && len(acc.Windows) == 0 && acc.Balance == "" {
		ui.Text("暂无用量数据").Style(mutedStyle)
	}
}
