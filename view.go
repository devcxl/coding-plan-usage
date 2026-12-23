package main

import (
	"fmt"

	"github.com/devcxl/coding-plan-usage/internal/model"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Brand colors and soft tinted backgrounds, light/dark paired so they follow
// the window's theme.
var (
	ocBrand  = s.LightDark(s.Hex("#0F9D76"), s.Hex("#3DD68C"))
	ocTint   = s.LightDark(s.Hex("#E4F6EF"), s.Hex("#12362C"))
	odBrand  = s.LightDark(s.Hex("#6D4AE0"), s.Hex("#A78BFA"))
	odTint   = s.LightDark(s.Hex("#EEEAFD"), s.Hex("#2A2348"))
	ccBrand  = s.LightDark(s.Hex("#D97706"), s.Hex("#FBBF24"))
	ccTint   = s.LightDark(s.Hex("#FEF3E2"), s.Hex("#3B2A14"))
	planTint = s.LightDark(s.Hex("#EEF2F7"), s.Hex("#2B3240"))
	errorBg  = s.LightDark(s.Hex("#FEF2F2"), s.Hex("#3B1E21"))
	warnBg   = s.LightDark(s.Hex("#FFFBEB"), s.Hex("#3A2E17"))
	noticeBg = s.LightDark(s.Hex("#F6F8FB"), s.Hex("#1A202B"))
)

var (
	pageStyle = s.Of(
		s.Width(s.Fill), s.Height(s.Fill), s.Padding(18, 18, 14, 18), s.Gap(14),
		s.Background(s.Palette.Background),
	)
	headerStyle = s.Of(s.Width(s.Fill), s.Direction(s.Horizontal), s.Gap(12), s.Align(s.Center))
	titleStyle  = s.Of(s.FontSize(20), s.FontWeight(s.Bold))
	mutedStyle  = s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
	cardStyle   = s.Of(
		s.Width(s.Fill), s.Padding(16), s.Gap(12), s.Radius(14),
		s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
		s.Shadow(s.BoxShadow{Y: 2, Blur: 10, Color: s.RGBA(0, 0, 0, 0.10)}),
	)
	accountBoxStyle = s.Of(
		s.Width(s.Fill), s.Padding(12), s.Gap(9), s.Radius(10),
		s.Background(s.Palette.SurfaceHover),
	)
	windowStyle = s.Of(s.Width(s.Fill), s.Gap(5))
	rowStyle    = s.Of(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center))
	noticeStyle = s.Of(s.Width(s.Fill), s.Padding(10, 12, 10, 12), s.Radius(8))
	planBadge   = s.Of(
		s.Background(planTint), s.TextColor(s.Palette.Text),
		s.FontSize(11), s.FontWeight(s.Medium),
	)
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
	ui.Watch(func() bool { return a.loginOpen.Get() }, func(open, prev bool) {
		if !open && prev {
			a.cancelLogin()
		}
	})

	ui.Column().Style(pageStyle).Children(func() {
		ui.Row().Style(headerStyle).Children(func() {
			ui.Column().Style(s.Gap(3), s.Grow(1)).Children(func() {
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
			ui.PrimaryButton(func() string {
				if a.loading.Get() {
					return "刷新中…"
				}
				return "刷新"
			}).Disabled(func() bool { return a.loading.Get() }).
				Style(s.Radius(9), s.FontSize(12), s.Padding(8, 14, 8, 14)).
				OnClick(a.Refresh)
		})

		ui.ScrollView().Style(s.Grow(1), s.Gap(14), s.Padding(0, 0, 10, 0)).Children(func() {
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
	a.loginDialog()
}

// providerCard draws one provider's card. Its header toggles the card;
// several accounts get a tinted box and a labelled row.
func (a *app) providerCard(ps model.ProviderStatus) {
	multi := len(ps.Accounts) > 1
	brand, tint, initials := providerLook(ps.ID)
	collapsedSig := a.collapsed[ps.ID]
	expanded := func() bool {
		if collapsedSig == nil {
			return true
		}
		return !collapsedSig.Get()
	}
	ui.Column().Style(cardStyle).Children(func() {
		ui.Box().Style(
			s.Width(s.Fill), s.Direction(s.Horizontal), s.Gap(10), s.Align(s.Center),
			s.Padding(6, 8, 6, 8), s.Radius(10),
			s.Cursor(s.CursorPointer),
			s.Hover(s.Background(s.Palette.SurfaceHover)),
		).OnClick(func() { a.toggleCollapsed(ps.ID) }).Children(func() {
			ui.Box().Style(
				s.Width(38), s.Height(38), s.Radius(11),
				s.Background(tint), s.Align(s.Center), s.Justify(s.Center),
			).Children(func() {
				ui.Text(initials).Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(brand))
			})
			ui.Column().Style(s.Gap(3), s.Grow(1)).Children(func() {
				ui.Row().Style(rowStyle).Children(func() {
					ui.Text(ps.Name).Style(s.Of(s.FontSize(15), s.FontWeight(s.Semibold), s.Grow(1)))
					switch {
					case multi:
						ui.Badge(fmt.Sprintf("%d 个账号", len(ps.Accounts))).Style(planBadge)
					case len(ps.Accounts) == 1 && ps.Accounts[0].Plan != "":
						ui.Badge(ps.Accounts[0].Plan).Style(planBadge)
					}
				})
				if !multi && len(ps.Accounts) == 1 {
					acc := ps.Accounts[0]
					if sub := model.FirstNonEmpty(acc.Label, acc.Account); sub != "" {
						ui.Text(sub).Style(mutedStyle)
					}
				}
			})
			a.providerSummary(ps)
			ui.Text(func() string {
				if expanded() {
					return "▾"
				}
				return "▸"
			}).Style(s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted)))
		})

		ui.Show(expanded, func() {
			label, action := "", func() {}
			switch ps.ID {
			case "opencode":
				label, action = "＋ 添加 OpenCode Go 账号", a.startOpenCodeKeyLogin
			case "opendesign":
				label, action = "＋ 登录 OpenDesign 账号", a.startOpenDesignLogin
			case "commandcode":
				label, action = "＋ 登录 Command Code 账号", a.startCommandCodeLogin
			}
			if label != "" {
				ui.Button(label).
					Style(s.Width(s.Fill), s.Radius(8), s.FontSize(12), s.Padding(6, 10, 6, 10)).
					OnClick(action)
			}
			if len(ps.Accounts) == 0 {
				ui.Text("暂无用量数据").Style(mutedStyle)
			}
			for i, acc := range ps.Accounts {
				acc := acc
				if multi {
					if i > 0 {
						ui.Divider()
					}
					ui.Column().Style(accountBoxStyle).Children(func() {
						ui.Row().Style(rowStyle).Children(func() {
							label := acc.Label
							if label == "" {
								label = fmt.Sprintf("账号 %d", i+1)
							}
							ui.Text(label).Style(s.Of(s.FontSize(13), s.FontWeight(s.Semibold), s.Grow(1)))
							if acc.Plan != "" {
								ui.Badge(acc.Plan).Style(planBadge)
							}
						})
						if acc.Account != "" {
							ui.Text(acc.Account).Style(mutedStyle)
						}
						a.accountBody(acc)
					})
				} else {
					a.accountBody(acc)
				}
			}
		})
	})
}

// providerSummary is the small pill in a provider's header: the highest
// usage among its accounts, or a status when there is no usage to show.
func (a *app) providerSummary(ps model.ProviderStatus) {
	text, color := "未配置", s.Palette.TextMuted
	if pct, ok := model.MaxUsed(ps); ok {
		text, color = model.PercentText(pct), usageColorToken(pct)
	} else {
		configured, failed := false, false
		for _, acc := range ps.Accounts {
			if acc.NotConfigured {
				continue
			}
			configured = true
			if acc.Error != "" {
				failed = true
			}
		}
		if configured {
			if failed {
				text, color = "异常", s.Palette.Danger
			} else {
				text = "—"
			}
		}
	}
	ui.Row().Style(
		s.Direction(s.Horizontal), s.Gap(5), s.Align(s.Center),
		s.Padding(4, 8, 4, 8), s.Radius(7), s.Background(noticeBg),
	).Children(func() {
		ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(color))
		ui.Text(text).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(color))
	})
}

// accountBody draws one account's quota windows, balance and messages.
func (a *app) accountBody(acc model.AccountStatus) {
	if acc.NotConfigured {
		a.notice(acc.Hint, noticeBg, s.Palette.TextMuted)
		return
	}
	if acc.Error != "" {
		a.notice(acc.Error, errorBg, s.Palette.Danger)
	}
	if acc.Warning != "" {
		a.notice(acc.Warning, warnBg, s.Palette.Warning)
	}
	for _, w := range acc.Windows {
		w := w
		ui.Column().Style(windowStyle).Children(func() {
			ui.Row().Style(rowStyle).Children(func() {
				ui.Text(w.Name).Style(s.Of(s.FontSize(12), s.FontWeight(s.Medium), s.Grow(1)))
				if w.Display != "" {
					ui.Text(w.Display).Style(mutedStyle)
				}
				ui.Text(model.PercentText(w.UsedPercent)).Style(s.Of(
					s.FontSize(13), s.FontWeight(s.Bold),
					s.TextColor(usageColorToken(w.UsedPercent)),
				))
			})
			ui.Meter(w.UsedPercent, 0, 100, &ui.MeterLevels{Warning: 75, Critical: 90}).
				Style(s.Height(8), s.Radius(4), s.Background(s.Palette.Border)).
				Label(w.Name)
			if !w.ResetsAt.IsZero() {
				ui.Text(func() string {
					return "↻ " + model.ResetText(a.now.Get(), w.ResetsAt)
				}).Style(mutedStyle)
			}
		})
	}
	if acc.Balance != "" {
		ui.Row().Style(
			s.Width(s.Fill), s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center),
			s.Padding(9, 12, 9, 12), s.Radius(8), s.Background(noticeBg),
		).Children(func() {
			ui.Text("钱包余额").Style(s.Of(mutedStyle, s.Grow(1)))
			ui.Text(acc.Balance).Style(s.FontSize(13), s.FontWeight(s.Semibold))
		})
	}
	if acc.Error == "" && acc.Warning == "" && len(acc.Windows) == 0 && acc.Balance == "" {
		ui.Text("暂无用量数据").Style(mutedStyle)
	}
}

func (a *app) notice(text string, bg, fg s.Color) {
	ui.Box().Style(noticeStyle, s.Background(bg)).Children(func() {
		ui.Text(text).Style(s.FontSize(12), s.TextColor(fg))
	})
}

func providerLook(id string) (brand, tint s.Color, initials string) {
	switch id {
	case "opencode":
		return ocBrand, ocTint, "OC"
	case "opendesign":
		return odBrand, odTint, "OD"
	case "commandcode":
		return ccBrand, ccTint, "CC"
	default:
		return s.Palette.Accent, noticeBg, "?"
	}
}

func usageColorToken(pct float64) s.Color {
	switch {
	case pct >= 90:
		return s.Palette.Danger
	case pct >= 75:
		return s.Palette.Warning
	default:
		return s.Palette.Success
	}
}
