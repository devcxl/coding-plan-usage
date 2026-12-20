package main

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"log"
	"math"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// app holds the dashboard's state. Signals are written on the main thread
// only: handlers, timers, and callbacks posted from fetch goroutines.
type app struct {
	providers         []providerDef
	status            map[string]*ui.Signal[*ProviderStatus]
	updated           *ui.Signal[time.Time]
	loading           *ui.Signal[bool]
	now               *ui.Signal[time.Time]
	startKey          *ui.Signal[int]
	collapsed         map[string]*ui.Signal[bool]
	loginOpen         *ui.Signal[bool]
	login             *ui.Signal[*loginState]
	opencodeKeyDraft  *ui.Signal[string]
	opencodeNameDraft *ui.Signal[string]

	interval time.Duration
	client   *UsageClient
	cfg      func() Config
	fetch    func(context.Context, Config) []ProviderStatus

	autoStart    bool
	ctx          *ui.Context
	cancelAuto   func()
	cancelClock  func()
	cancelFetch  context.CancelFunc
	pendingAgain bool
	closed       bool
	closedCh     chan struct{}
	closeOnce    sync.Once
	statePath    string
	accountsPath string
	loginCancel  context.CancelFunc

	tray             *mygo.Tray
	win              *mygo.Window
	lastTip          string
	lastIcon         []byte
	lastIconTemplate bool
}

func newApp() *app {
	client := defaultUsageClient()
	a := &app{
		providers:         providerDefs,
		status:            make(map[string]*ui.Signal[*ProviderStatus], len(providerDefs)),
		updated:           ui.NewSignal(time.Time{}),
		loading:           ui.NewSignal(false),
		now:               ui.NewSignal(time.Now()),
		startKey:          ui.NewSignal(1),
		collapsed:         make(map[string]*ui.Signal[bool], len(providerDefs)),
		loginOpen:         ui.NewSignal(false),
		login:             ui.NewSignal[*loginState](nil),
		opencodeKeyDraft:  ui.NewSignal(""),
		opencodeNameDraft: ui.NewSignal(""),
		interval:          300 * time.Second,
		client:            client,
		cfg:               systemCredentialConfig,
		closedCh:          make(chan struct{}),
	}
	for _, def := range providerDefs {
		a.status[def.ID] = ui.NewSignal(&ProviderStatus{ID: def.ID, Name: def.Name})
		a.collapsed[def.ID] = ui.NewSignal(false)
	}
	a.fetch = func(ctx context.Context, cfg Config) []ProviderStatus {
		return client.Fetch(ctx, cfg)
	}
	return a
}

// Refresh starts a background fetch. It must be called on the main thread.
// Config and credential files are read inside the goroutine too, so slow
// files or slow networks never block the window.
func (a *app) Refresh() {
	if a.ctx == nil || a.closed {
		return
	}
	if a.loading.Peek() {
		a.pendingAgain = true
		return
	}
	c := a.ctx
	a.loading.Set(true)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	a.cancelFetch = cancel
	go func() {
		defer cancel()
		cfg := a.cfg()
		results := a.fetch(ctx, cfg)
		select {
		case <-a.closedCh:
			return
		default:
		}
		c.Post(func() {
			if a.closed {
				return
			}
			if iv := cfg.refreshInterval(); iv != a.interval {
				a.interval = iv
				a.scheduleAuto()
			}
			a.apply(results, time.Now())
		})
	}()
}

// apply stores fetched results in signals. It runs on the main thread.
func (a *app) apply(results []ProviderStatus, at time.Time) {
	for i := range results {
		st := results[i]
		if sig, ok := a.status[st.ID]; ok {
			sig.Set(&st)
		}
	}
	a.updated.Set(at)
	a.now.Set(at)
	a.loading.Set(false)
	a.updateTray()
	if a.pendingAgain {
		a.pendingAgain = false
		a.Refresh()
	}
}

func (a *app) orderedStatuses() []ProviderStatus {
	out := make([]ProviderStatus, 0, len(a.providers))
	for _, def := range a.providers {
		if p := a.status[def.ID].Peek(); p != nil {
			out = append(out, *p)
		}
	}
	return out
}

// Start launches the first fetch and the periodic timers. Call it once the
// window's view has been made, so a.ctx is set.
func (a *app) Start() {
	if a.ctx == nil {
		return
	}
	a.Refresh()
	a.scheduleAuto()
	a.scheduleClock()
}

func (a *app) scheduleAuto() {
	if a.ctx == nil || a.closed {
		return
	}
	if a.cancelAuto != nil {
		a.cancelAuto()
	}
	a.cancelAuto = a.ctx.After(a.interval, func() {
		a.scheduleAuto()
		a.Refresh()
	})
}

func (a *app) scheduleClock() {
	if a.ctx == nil || a.closed {
		return
	}
	if a.cancelClock != nil {
		a.cancelClock()
	}
	a.cancelClock = a.ctx.After(20*time.Second, func() {
		a.now.Set(time.Now())
		a.scheduleClock()
	})
}

func (a *app) stopTimers() {
	a.closed = true
	a.closeOnce.Do(func() { close(a.closedCh) })
	a.cancelLogin()
	if a.cancelFetch != nil {
		a.cancelFetch()
		a.cancelFetch = nil
	}
	if a.cancelAuto != nil {
		a.cancelAuto()
		a.cancelAuto = nil
	}
	if a.cancelClock != nil {
		a.cancelClock()
		a.cancelClock = nil
	}
}

// ---- formatting ------------------------------------------------------------

func percentText(p float64) string {
	if math.IsNaN(p) || math.IsInf(p, 0) {
		return "—"
	}
	rounded := math.Round(p)
	if math.Abs(p-rounded) < 0.05 {
		return fmt.Sprintf("%.0f%%", rounded)
	}
	return fmt.Sprintf("%.1f%%", p)
}

func resetText(now, resetAt time.Time) string {
	if resetAt.IsZero() {
		return ""
	}
	d := resetAt.Sub(now)
	if d <= 0 {
		return "即将重置"
	}
	days := int(d / (24 * time.Hour))
	d -= time.Duration(days) * 24 * time.Hour
	hours := int(d / time.Hour)
	d -= time.Duration(hours) * time.Hour
	mins := int(d / time.Minute)
	switch {
	case days > 0:
		return fmt.Sprintf("%d 天 %d 小时后重置", days, hours)
	case hours > 0:
		return fmt.Sprintf("%d 小时 %d 分钟后重置", hours, mins)
	default:
		if mins < 1 {
			mins = 1
		}
		return fmt.Sprintf("%d 分钟后重置", mins)
	}
}

// maxUsed returns the highest used percentage among all windows of all
// accounts of a provider. The tray shows each provider once, so its bar and
// summary follow the account closest to its limit.
func maxUsed(st ProviderStatus) (float64, bool) {
	best, found := 0.0, false
	for _, acc := range st.Accounts {
		if acc.NotConfigured {
			continue
		}
		for _, w := range acc.Windows {
			if !found || w.UsedPercent > best {
				best, found = w.UsedPercent, true
			}
		}
	}
	return best, found
}

// tooltipText is the tray's summary of all three providers.
func tooltipText(statuses []ProviderStatus) string {
	parts := make([]string, 0, len(statuses))
	for _, st := range statuses {
		if pct, ok := maxUsed(st); ok {
			parts = append(parts, st.Name+" "+percentText(pct))
		} else {
			parts = append(parts, st.Name+" —")
		}
	}
	return "Coding Plan Usage\n" + strings.Join(parts, " · ")
}

// ---- tray icon -------------------------------------------------------------

// drawTrayIcon draws three bars (one per provider) showing how much of each
// plan is used: green under 75%, amber to 90%, red above. Missing providers
// draw as an empty track.
func drawTrayIcon(statuses []ProviderStatus, template bool) []byte {
	const size = 32
	img := image.NewNRGBA(image.Rect(0, 0, size, size))

	if template {
		ink := color.NRGBA{A: 255}
		for i := 0; i < 3; i++ {
			y := 7 + i*7
			drawRoundRect(img, 5, y, 26, y+4, 2, color.NRGBA{A: 40})
			if i < len(statuses) {
				if pct, ok := maxUsed(statuses[i]); ok {
					w := int(math.Round(20 * clampPct(pct) / 100))
					if w < 1 {
						w = 1
					}
					drawRoundRect(img, 5, y, 5+w, y+4, 2, ink)
				}
			}
		}
	} else {
		bg := color.NRGBA{R: 31, G: 41, B: 55, A: 255}
		drawRoundRect(img, 2, 2, 30, 30, 7, bg)
		track := color.NRGBA{R: 255, G: 255, B: 255, A: 45}
		for i := 0; i < 3; i++ {
			y := 8 + i*7
			drawRoundRect(img, 6, y, 26, y+4, 2, track)
			if i < len(statuses) {
				if pct, ok := maxUsed(statuses[i]); ok {
					w := int(math.Round(20 * clampPct(pct) / 100))
					if w < 1 {
						w = 1
					}
					drawRoundRect(img, 6, y, 6+w, y+4, 2, usageColor(pct))
				}
			}
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

func usageColor(pct float64) color.NRGBA {
	switch {
	case pct >= 90:
		return color.NRGBA{R: 235, G: 87, B: 87, A: 255}
	case pct >= 75:
		return color.NRGBA{R: 240, G: 173, B: 78, A: 255}
	default:
		return color.NRGBA{R: 63, G: 185, B: 120, A: 255}
	}
}

func clampPct(p float64) float64 {
	if math.IsNaN(p) || p < 0 {
		return 0
	}
	if p > 100 {
		return 100
	}
	return p
}

// drawRoundRect fills a rounded rectangle. The bounds are half-open.
func drawRoundRect(img *image.NRGBA, x0, y0, x1, y1, r int, c color.NRGBA) {
	if x1 <= x0 || y1 <= y0 {
		return
	}
	if r > (x1-x0)/2 {
		r = (x1 - x0) / 2
	}
	if r > (y1-y0)/2 {
		r = (y1 - y0) / 2
	}
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			dx, dy := 0, 0
			if x < x0+r {
				dx = x0 + r - x
			} else if x >= x1-r {
				dx = x - (x1 - r - 1)
			}
			if y < y0+r {
				dy = y0 + r - y
			} else if y >= y1-r {
				dy = y - (y1 - r - 1)
			}
			if dx*dx+dy*dy > r*r {
				continue
			}
			img.SetNRGBA(x, y, blendOver(img.NRGBAAt(x, y), c))
		}
	}
}

func blendOver(dst, src color.NRGBA) color.NRGBA {
	if src.A == 255 {
		return src
	}
	a := float64(src.A) / 255
	ia := 1 - a
	return color.NRGBA{
		R: uint8(float64(src.R)*a + float64(dst.R)*ia),
		G: uint8(float64(src.G)*a + float64(dst.G)*ia),
		B: uint8(float64(src.B)*a + float64(dst.B)*ia),
		A: uint8(float64(src.A) + float64(dst.A)*ia),
	}
}

func (a *app) updateTray() {
	if a.tray == nil {
		return
	}
	statuses := a.orderedStatuses()
	if tip := tooltipText(statuses); tip != a.lastTip {
		a.tray.SetToolTip(tip)
		a.lastTip = tip
	}
	template := runtime.GOOS == "darwin"
	icon := drawTrayIcon(statuses, template)
	if !bytes.Equal(icon, a.lastIcon) || template != a.lastIconTemplate {
		a.tray.SetIcon(icon, template)
		a.lastIcon = icon
		a.lastIconTemplate = template
	}
}

// enablePersistence remembers which provider cards are collapsed in path's
// ui-state.json. Tests leave the path empty to avoid touching user files.
func (a *app) enablePersistence(path string) {
	a.statePath = path
	for id, collapsed := range loadSavedUIState(path) {
		if sig, ok := a.collapsed[id]; ok {
			sig.Set(collapsed)
		}
	}
}

// toggleCollapsed flips one provider card and saves the state.
func (a *app) toggleCollapsed(id string) {
	sig := a.collapsed[id]
	if sig == nil {
		return
	}
	sig.Update(func(v bool) bool { return !v })
	if a.statePath == "" {
		return
	}
	saved := make(map[string]bool, len(a.providers))
	for _, def := range a.providers {
		if a.collapsed[def.ID].Peek() {
			saved[def.ID] = true
		}
	}
	_ = saveUIState(a.statePath, saved)
}

// ---- real app setup --------------------------------------------------------

func (a *app) ready() {
	// The view runs after NewWindow returns; it posts Start once it has
	// taken its ui.Context.
	a.autoStart = true
	a.win = mygo.NewWindow(mygo.WindowOptions{
		Title:     "Coding Plan Usage",
		Width:     440,
		Height:    720,
		MinWidth:  360,
		MinHeight: 460,
		StateKey:  "main",
		Content:   ui.View(a.view),
	})
	a.win.OnClose(func(e *mygo.CloseEvent) {
		if !e.Quitting {
			e.PreventDefault()
			a.win.Hide()
		}
	})

	show := func() {
		a.win.Show()
		a.win.Focus()
	}
	toggle := func() {
		if a.win.IsVisible() {
			a.win.Hide()
		} else {
			a.win.Show()
		}
	}

	statuses := a.orderedStatuses()
	tray, err := mygo.NewTray(mygo.TrayOptions{
		ID:             "main",
		Icon:           drawTrayIcon(statuses, runtime.GOOS == "darwin"),
		IconIsTemplate: runtime.GOOS == "darwin",
		ToolTip:        tooltipText(statuses),
	})
	if err != nil {
		// The dashboard still works if the desktop has no tray host.
		log.Printf("tray unavailable: %v", err)
	} else {
		a.tray = tray
		menu := mygo.NewMenu([]*mygo.MenuItem{
			{Label: "打开仪表盘", Click: func(*mygo.MenuItem, *mygo.Window) { show() }},
			{Label: "立即刷新", Click: func(*mygo.MenuItem, *mygo.Window) { a.Refresh() }},
			mygo.Separator(),
			{Label: "退出", Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }},
		})
		if runtime.GOOS == "linux" {
			tray.SetMenu(menu)
			tray.OnClick(toggle)
		} else {
			tray.OnClick(toggle)
			tray.OnRightClick(func() {
				a.win.Hide()
				tray.SetMenu(menu)
				defer tray.SetMenu(nil)
				tray.PopUpMenu()
			})
		}
		mygo.App.OnWillQuit(func(*mygo.QuitEvent) { tray.Destroy() })
	}

	if !a.win.IsVisible() {
		a.win.Show()
	}
}

// refreshStub lets tests apply data without a network call.
func (a *app) refreshStub(results []ProviderStatus) {
	a.apply(results, time.Unix(1_000_000, 0))
}
