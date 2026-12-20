package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// WindowUsage is one quota window of a coding plan, e.g. the 5-hour or
// weekly window. UsedPercent is how much of it has been spent (0-100+).
type WindowUsage struct {
	Name        string
	UsedPercent float64
	Display     string
	ResetsAt    time.Time
}

// AccountStatus is one account of a provider: its plan, quota windows and
// any error or hint to show on its row.
type AccountStatus struct {
	Label         string
	Plan          string
	Account       string
	Balance       string
	Windows       []WindowUsage
	Error         string
	Warning       string
	NotConfigured bool
	Hint          string
}

// ProviderStatus is what one provider card shows: one or more accounts.
type ProviderStatus struct {
	ID       string
	Name     string
	Accounts []AccountStatus
	Updated  time.Time
}

// OpenCodeAccount is one OpenCode Go credential.
type OpenCodeAccount struct {
	Name   string
	APIKey string
}

// OpenDesignAccount is one OpenDesign account (control key + optional
// workspace).
type OpenDesignAccount struct {
	Name        string
	ControlKey  string
	WorkspaceID string
}

// CommandCodeAccount is one Command Code credential.
type CommandCodeAccount struct {
	Name   string
	APIKey string
}

// Config holds the credentials this app uses. They come from the app's
// config file, environment variables and the tools' own sign-in files.
type Config struct {
	RefreshSeconds      int
	OpenCodeAccounts    []OpenCodeAccount
	OpenDesignAccounts  []OpenDesignAccount
	CommandCodeAccounts []CommandCodeAccount
}

const (
	defaultOpenCodeURL       = "https://opencode.ai/zen/go/v1/usage"
	defaultCommandCodeBase   = "https://api.commandcode.ai"
	defaultCommandCodeStudio = "https://commandcode.ai"
	defaultOpenDesignBase    = "https://amr-api.open-design.ai"
)

// UsageClient fetches the three providers. Its URLs are fields so tests can
// point them at a local server.
type UsageClient struct {
	HTTP              *http.Client
	OpenCodeURL       string
	CommandCodeBase   string
	CommandCodeStudio string
	OpenDesignBase    string
}

func defaultUsageClient() *UsageClient {
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   8 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSHandshakeTimeout:   8 * time.Second,
		ResponseHeaderTimeout: 12 * time.Second,
		IdleConnTimeout:       60 * time.Second,
		MaxIdleConnsPerHost:   4,
	}
	return &UsageClient{
		HTTP:              &http.Client{Timeout: 20 * time.Second, Transport: transport},
		OpenCodeURL:       defaultOpenCodeURL,
		CommandCodeBase:   defaultCommandCodeBase,
		CommandCodeStudio: defaultCommandCodeStudio,
		OpenDesignBase:    defaultOpenDesignBase,
	}
}

// Fetch queries all three providers (and every configured account of each)
// concurrently and returns one status per provider, in the app's fixed order
// (OpenCode, OpenDesign, Command Code).
func (c *UsageClient) Fetch(ctx context.Context, cfg Config) []ProviderStatus {
	out := make([]ProviderStatus, len(providerDefs))
	var wg sync.WaitGroup
	for i, def := range providerDefs {
		wg.Add(1)
		go func(i int, def providerDef) {
			defer wg.Done()
			st := ProviderStatus{ID: def.ID, Name: def.Name, Updated: time.Now()}
			switch def.ID {
			case "opencode":
				st.Accounts = fetchAllAccounts(ctx, cfg.OpenCodeAccounts, c.fetchOpenCodeAccount, openCodeNotConfigured())
			case "opendesign":
				st.Accounts = fetchAllAccounts(ctx, cfg.OpenDesignAccounts, c.fetchOpenDesignAccount, openDesignNotConfigured())
			case "commandcode":
				st.Accounts = fetchAllAccounts(ctx, cfg.CommandCodeAccounts, c.fetchCommandCodeAccount, commandCodeNotConfigured())
			}
			assignAccountLabels(st.Accounts)
			out[i] = st
		}(i, def)
	}
	wg.Wait()
	return out
}

// fetchAllAccounts queries every account of one provider concurrently,
// keeping the configured order. With no accounts it returns the provider's
// "not configured" hint row.
func fetchAllAccounts[A any](ctx context.Context, accounts []A, fetch func(context.Context, A) AccountStatus, fallback AccountStatus) []AccountStatus {
	if len(accounts) == 0 {
		return []AccountStatus{fallback}
	}
	out := make([]AccountStatus, len(accounts))
	var wg sync.WaitGroup
	for i, acc := range accounts {
		wg.Add(1)
		go func(i int, acc A) {
			defer wg.Done()
			out[i] = fetch(ctx, acc)
		}(i, acc)
	}
	wg.Wait()
	return out
}

// assignAccountLabels names unnamed accounts when a provider has several,
// so the user can tell them apart.
func assignAccountLabels(accounts []AccountStatus) {
	if len(accounts) < 2 {
		return
	}
	for i := range accounts {
		if strings.TrimSpace(accounts[i].Label) == "" {
			accounts[i].Label = fmt.Sprintf("账号 %d", i+1)
		}
	}
}

type providerDef struct {
	ID   string
	Name string
}

var providerDefs = []providerDef{
	{ID: "opencode", Name: "OpenCode Go"},
	{ID: "opendesign", Name: "OpenDesign"},
	{ID: "commandcode", Name: "Command Code"},
}

// ---- shared helpers --------------------------------------------------------

// flexFloat accepts a JSON number or a string holding a number.
type flexFloat float64

func (f *flexFloat) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "" || s == "null" {
		return nil
	}
	if strings.HasPrefix(s, `"`) {
		var str string
		if err := json.Unmarshal(b, &str); err != nil {
			return err
		}
		str = strings.TrimSpace(str)
		if str == "" {
			return nil
		}
		n, err := strconv.ParseFloat(str, 64)
		if err != nil {
			return fmt.Errorf("not a number: %q", str)
		}
		*f = flexFloat(n)
		return nil
	}
	var n float64
	if err := json.Unmarshal(b, &n); err != nil {
		return err
	}
	*f = flexFloat(n)
	return nil
}

func (f *flexFloat) ptr() *float64 {
	if f == nil {
		return nil
	}
	v := float64(*f)
	return &v
}

// flexTime accepts RFC 3339 strings, unix seconds or unix milliseconds.
// Zero and null mean "no time".
type flexTime struct {
	Time time.Time
	Set  bool
}

func (t *flexTime) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "" || s == "null" || s == "0" {
		return nil
	}
	if strings.HasPrefix(s, `"`) {
		var str string
		if err := json.Unmarshal(b, &str); err != nil {
			return err
		}
		str = strings.TrimSpace(str)
		if str == "" {
			return nil
		}
		if v, err := time.Parse(time.RFC3339Nano, str); err == nil {
			t.Time, t.Set = v, true
			return nil
		}
		n, err := strconv.ParseFloat(str, 64)
		if err != nil {
			return fmt.Errorf("not a time: %q", str)
		}
		return t.setUnix(n)
	}
	var n float64
	if err := json.Unmarshal(b, &n); err != nil {
		return err
	}
	return t.setUnix(n)
}

func (t *flexTime) setUnix(n float64) error {
	if n <= 0 || math.IsNaN(n) || math.IsInf(n, 0) {
		return nil
	}
	if n < 1e11 {
		n *= 1000
	}
	t.Time = time.UnixMilli(int64(n))
	t.Set = true
	return nil
}

func (t flexTime) value() time.Time {
	if !t.Set {
		return time.Time{}
	}
	return t.Time
}

// getJSON does a GET and decodes a JSON body into v. It returns the HTTP
// status code so callers can give precise errors (and try a fallback).
func (c *UsageClient) getJSON(ctx context.Context, method, rawURL, key string, extraHeaders map[string]string, v any) (int, error) {
	req, err := http.NewRequestWithContext(ctx, method, rawURL, nil)
	if err != nil {
		return 0, err
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	req.Header.Set("Accept", "application/json")
	for k, val := range extraHeaders {
		req.Header.Set(k, val)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return 0, fmt.Errorf("网络请求失败: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return resp.StatusCode, fmt.Errorf("读取响应失败: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp.StatusCode, &httpStatusError{Status: resp.StatusCode, Body: snippet(body)}
	}
	if v != nil {
		if err := json.Unmarshal(body, v); err != nil {
			return resp.StatusCode, fmt.Errorf("响应格式无法解析: %w", err)
		}
	}
	return resp.StatusCode, nil
}

type httpStatusError struct {
	Status int
	Body   string
}

func (e *httpStatusError) Error() string {
	if e.Body != "" {
		return fmt.Sprintf("HTTP %d: %s", e.Status, e.Body)
	}
	return fmt.Sprintf("HTTP %d", e.Status)
}

func statusOf(err error) int {
	var se *httpStatusError
	if errors.As(err, &se) {
		return se.Status
	}
	return 0
}

// snippet keeps a short, single-line piece of an error body, without the
// API keys this app holds.
func snippet(b []byte) string {
	s := strings.Join(strings.Fields(string(b)), " ")
	// Never echo anything that looks like a bearer token.
	if strings.HasPrefix(strings.ToLower(s), "bearer ") {
		s = ""
	}
	if len(s) > 160 {
		s = s[:160] + "…"
	}
	return s
}

func authMessage(name string, status int) string {
	switch status {
	case http.StatusUnauthorized:
		return name + " API Key 无效或已过期 (HTTP 401)"
	case http.StatusForbidden:
		return name + " API Key 没有访问权限或未订阅对应套餐 (HTTP 403)"
	default:
		return fmt.Sprintf("%s 请求失败 (HTTP %d)", name, status)
	}
}

func roundPercent(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(math.Max(0, v)*10) / 10
}

// ---- OpenCode Go -----------------------------------------------------------

func openCodeNotConfigured() AccountStatus {
	return AccountStatus{
		NotConfigured: true,
		Hint:          "未配置 API Key。在 ~/.config/coding-plan-usage/config.json 的 opencode 数组里填写 apiKey，或设置环境变量 OPENCODE_GO_API_KEY。",
	}
}

func (c *UsageClient) fetchOpenCodeAccount(ctx context.Context, acc OpenCodeAccount) AccountStatus {
	st := AccountStatus{Label: strings.TrimSpace(acc.Name)}
	key := strings.TrimSpace(acc.APIKey)
	if key == "" {
		st.NotConfigured = true
		st.Hint = "该账号的 apiKey 为空，请检查配置文件。"
		return st
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	var body struct {
		Usage map[string]struct {
			Status   string     `json:"status"`
			Percent  *flexFloat `json:"percent"`
			ResetsAt flexTime   `json:"resetsAt"`
		} `json:"usage"`
	}
	_, err := c.getJSON(ctx, http.MethodGet, c.OpenCodeURL, key, nil, &body)
	if err != nil {
		code := statusOf(err)
		if code == http.StatusForbidden {
			st.Error = "API Key 有效，但没有 OpenCode Go 订阅 (HTTP 403)"
		} else if code == http.StatusUnauthorized || code == http.StatusTooManyRequests {
			st.Error = authMessage("OpenCode Go", code)
		} else {
			st.Error = "OpenCode Go 查询失败: " + err.Error()
		}
		return st
	}
	windows, err := parseOpenCodeUsage(body.Usage)
	if err != nil {
		st.Error = err.Error()
		return st
	}
	st.Plan = "Go"
	st.Windows = windows
	return st
}

func parseOpenCodeUsage(usage map[string]struct {
	Status   string     `json:"status"`
	Percent  *flexFloat `json:"percent"`
	ResetsAt flexTime   `json:"resetsAt"`
}) ([]WindowUsage, error) {
	order := []struct{ key, name string }{
		{"rolling", "5 小时"},
		{"weekly", "每周"},
		{"monthly", "每月"},
	}
	var out []WindowUsage
	for _, o := range order {
		w, ok := usage[o.key]
		if !ok || w.Percent == nil {
			continue
		}
		pct := float64(*w.Percent)
		uw := WindowUsage{Name: o.name, UsedPercent: roundPercent(pct)}
		if pct > 0 {
			uw.ResetsAt = w.ResetsAt.value()
		}
		out = append(out, uw)
	}
	if len(out) == 0 {
		return nil, errors.New("OpenCode Go 返回了无法识别的用量数据")
	}
	return out, nil
}

// ---- Command Code ----------------------------------------------------------

type ccWindowLimits struct {
	Limited  *bool    `json:"limited"`
	FiveHour *ccLimit `json:"fiveHour"`
	Weekly   *ccLimit `json:"weekly"`
}

type ccLimit struct {
	Used    *flexFloat `json:"used"`
	Cap     *flexFloat `json:"cap"`
	ResetAt flexTime   `json:"resetAt"`
}

type ccCredits struct {
	MonthlyCredits   *flexFloat      `json:"monthlyCredits"`
	PurchasedCredits *flexFloat      `json:"purchasedCredits"`
	FreeCredits      *flexFloat      `json:"freeCredits"`
	PlanID           string          `json:"planId"`
	WindowLimits     *ccWindowLimits `json:"windowLimits"`
}

type ccCreditsResponse struct {
	Credits      *ccCredits      `json:"credits"`
	WindowLimits *ccWindowLimits `json:"windowLimits"`
}

type ccSubscription struct {
	PlanID             string   `json:"planId"`
	Status             string   `json:"status"`
	CurrentPeriodStart flexTime `json:"currentPeriodStart"`
	CurrentPeriodEnd   flexTime `json:"currentPeriodEnd"`
	CancelAtPeriodEnd  *bool    `json:"cancelAtPeriodEnd"`
}

type ccSubscriptionResponse struct {
	Success *bool           `json:"success"`
	Data    *ccSubscription `json:"data"`
}

type ccPlanInfo struct {
	Name    string
	Monthly float64
	Units   bool
}

// Longest prefixes first, so individual-goat matches before individual-go.
var ccPlans = []struct {
	Prefix string
	Info   ccPlanInfo
}{
	{"individual-provider", ccPlanInfo{Name: "Provider"}},
	{"individual-pro-v1", ccPlanInfo{Name: "Pro", Monthly: 80, Units: true}},
	{"individual-goat", ccPlanInfo{Name: "GOAT", Monthly: 70, Units: true}},
	{"individual-ultra", ccPlanInfo{Name: "Ultra", Monthly: 300}},
	{"individual-max", ccPlanInfo{Name: "Max", Monthly: 150}},
	{"individual-pro", ccPlanInfo{Name: "Pro", Monthly: 30, Units: true}},
	{"individual-go", ccPlanInfo{Name: "Go", Monthly: 10, Units: true}},
	{"teams-pro", ccPlanInfo{Name: "Teams Pro", Monthly: 40}},
}

func ccPlanOf(id string) (ccPlanInfo, bool) {
	s := strings.ToLower(strings.TrimSpace(id))
	s = strings.ReplaceAll(s, "_", "-")
	for _, p := range ccPlans {
		if strings.HasPrefix(s, p.Prefix) {
			return p.Info, true
		}
	}
	return ccPlanInfo{}, false
}

func money(v float64) string {
	return fmt.Sprintf("$%.2f", v)
}

func moneyPrecise(v float64) string {
	s := fmt.Sprintf("%.4f", v)
	s = strings.TrimRight(s, "0")
	dot := strings.IndexByte(s, '.')
	if dot < 0 {
		s += ".00"
	} else if frac := len(s) - dot - 1; frac < 2 {
		s += strings.Repeat("0", 2-frac)
	}
	return "$" + s
}

func creditsDisplay(v float64) string {
	if math.Abs(v-math.Round(v)) < 0.005 {
		return fmt.Sprintf("%.0f", math.Round(v))
	}
	return fmt.Sprintf("%.2f", v)
}

func deref(v *flexFloat) (float64, bool) {
	if v == nil {
		return 0, false
	}
	return float64(*v), true
}

func commandCodeNotConfigured() AccountStatus {
	return AccountStatus{
		NotConfigured: true,
		Hint:          "未配置 API Key。运行 commandcode login，或在 ~/.config/coding-plan-usage/config.json 的 commandcode 数组里填写 apiKey，或设置环境变量 COMMANDCODE_API_KEY。",
	}
}

func (c *UsageClient) fetchCommandCodeAccount(ctx context.Context, acc CommandCodeAccount) AccountStatus {
	st := AccountStatus{Label: strings.TrimSpace(acc.Name)}
	key := strings.TrimSpace(acc.APIKey)
	if key == "" {
		st.NotConfigured = true
		st.Hint = "该账号的 apiKey 为空，请检查配置文件。"
		return st
	}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	st, retryLegacy := c.fetchCommandCodeV1(ctx, key, st)
	if retryLegacy {
		return c.fetchCommandCodeLegacy(ctx, key, st)
	}
	return st
}

// fetchCommandCodeV1 uses the /v1 billing endpoints. It reports retryLegacy
// when those endpoints don't exist (older or different accounts), so the
// caller can try the CLI's /alpha control-plane routes.
func (c *UsageClient) fetchCommandCodeV1(ctx context.Context, key string, st AccountStatus) (AccountStatus, bool) {
	base := strings.TrimRight(c.CommandCodeBase, "/")
	var creditsResp ccCreditsResponse
	code, err := c.getJSON(ctx, http.MethodGet, base+"/v1/billing/credits", key, nil, &creditsResp)
	if err != nil {
		if code == http.StatusNotFound || (code == http.StatusOK && creditsResp.Credits == nil) {
			return st, true
		}
		if code == http.StatusUnauthorized || code == http.StatusForbidden {
			st.Error = authMessage("Command Code", code)
		} else {
			st.Error = "Command Code 查询失败: " + err.Error()
		}
		return st, false
	}
	if creditsResp.Credits == nil {
		return st, true
	}
	var sub ccSubscriptionResponse
	// A subscription read failure is not fatal: the credits still show.
	if _, err := c.getJSON(ctx, http.MethodGet, base+"/v1/billing/subscriptions", key, nil, &sub); err == nil {
		// read ok
	} else if statusOf(err) == http.StatusUnauthorized {
		st.Error = authMessage("Command Code", http.StatusUnauthorized)
		return st, false
	}
	data := ccDataFromV1(creditsResp)
	if sub.Data != nil {
		data.PlanID = firstNonEmpty(data.PlanID, sub.Data.PlanID)
		data.PeriodEnd = sub.Data.CurrentPeriodEnd.value()
		data.Status = sub.Data.Status
		if sub.Data.CancelAtPeriodEnd != nil && *sub.Data.CancelAtPeriodEnd {
			st.Warning = "订阅已取消，到期后不再续费"
		}
	}
	return buildCommandCodeStatus(st, data), false
}

func (c *UsageClient) fetchCommandCodeLegacy(ctx context.Context, key string, st AccountStatus) AccountStatus {
	base := strings.TrimRight(c.CommandCodeBase, "/")
	// /alpha/whoami tells the organization whose credits these are.
	var who struct {
		Org *struct {
			ID string `json:"id"`
		} `json:"org"`
	}
	if _, err := c.getJSON(ctx, http.MethodGet, base+"/alpha/whoami?limits=1", key, nil, &who); err != nil {
		code := statusOf(err)
		if code == http.StatusUnauthorized || code == http.StatusForbidden {
			st.Error = authMessage("Command Code", code)
		} else {
			st.Error = "Command Code 查询失败: " + err.Error()
		}
		return st
	}
	orgID := ""
	if who.Org != nil {
		orgID = who.Org.ID
	}
	q := url.Values{}
	if orgID != "" {
		q.Set("orgId", orgID)
	}
	creditsURL := base + "/alpha/billing/credits"
	if len(q) > 0 {
		creditsURL += "?" + q.Encode()
	}
	var creditsResp ccCreditsResponse
	if _, err := c.getJSON(ctx, http.MethodGet, creditsURL, key, nil, &creditsResp); err != nil {
		if statusOf(err) == http.StatusUnauthorized || statusOf(err) == http.StatusForbidden {
			st.Error = authMessage("Command Code", statusOf(err))
		} else {
			st.Error = "Command Code 查询失败: " + err.Error()
		}
		return st
	}
	if creditsResp.Credits == nil {
		st.Error = "Command Code 返回了无法识别的额度数据"
		return st
	}
	var subResp struct {
		Data *ccSubscription `json:"data"`
	}
	subURL := base + "/alpha/billing/subscriptions"
	if len(q) > 0 {
		subURL += "?" + q.Encode()
	}
	// The subscription is helpful for the plan name and period end, but the
	// credits read alone is enough to show the windows.
	_, _ = c.getJSON(ctx, http.MethodGet, subURL, key, nil, &subResp)
	data := ccDataFromV1(creditsResp)
	var periodStart time.Time
	if subResp.Data != nil {
		data.PlanID = firstNonEmpty(data.PlanID, subResp.Data.PlanID)
		data.PeriodEnd = subResp.Data.CurrentPeriodEnd.value()
		data.Status = subResp.Data.Status
		periodStart = subResp.Data.CurrentPeriodStart.value()
		if subResp.Data.CancelAtPeriodEnd != nil && *subResp.Data.CancelAtPeriodEnd {
			st.Warning = "订阅已取消，到期后不再续费"
		}
	}
	sq := url.Values{}
	if orgID != "" {
		sq.Set("orgId", orgID)
	}
	if !periodStart.IsZero() {
		sq.Set("since", periodStart.UTC().Format(time.RFC3339))
	}
	var summary struct {
		TotalCost *flexFloat `json:"totalCost"`
	}
	if _, err := c.getJSON(ctx, http.MethodGet, base+"/alpha/usage/summary?"+sq.Encode(), key, nil, &summary); err == nil {
		if v, ok := deref(summary.TotalCost); ok {
			data.TotalCost = &v
		}
	}
	return buildCommandCodeStatus(st, data)
}

type ccData struct {
	MonthlyCredits   float64
	HasMonthly       bool
	PurchasedCredits float64
	FreeCredits      float64
	PlanID           string
	Status           string
	Limited          *bool
	FiveHour         *ccLimit
	Weekly           *ccLimit
	PeriodEnd        time.Time
	TotalCost        *float64
}

func ccDataFromV1(r ccCreditsResponse) ccData {
	if r.Credits == nil {
		return ccData{}
	}
	d := ccData{
		MonthlyCredits:   max0(derefOr(r.Credits.MonthlyCredits, 0)),
		HasMonthly:       r.Credits.MonthlyCredits != nil,
		PurchasedCredits: max0(derefOr(r.Credits.PurchasedCredits, 0)),
		FreeCredits:      max0(derefOr(r.Credits.FreeCredits, 0)),
		PlanID:           r.Credits.PlanID,
	}
	wl := r.WindowLimits
	if wl == nil {
		wl = r.Credits.WindowLimits
	}
	if wl != nil {
		d.Limited = wl.Limited
		d.FiveHour = wl.FiveHour
		d.Weekly = wl.Weekly
	}
	return d
}

func max0(v float64) float64 {
	if v < 0 || math.IsNaN(v) {
		return 0
	}
	return v
}

func derefOr(v *flexFloat, fallback float64) float64 {
	if v == nil {
		return fallback
	}
	return float64(*v)
}

func ccLimitWindow(l *ccLimit, name string) (WindowUsage, bool) {
	if l == nil {
		return WindowUsage{}, false
	}
	used, okU := deref(l.Used)
	cap, okC := deref(l.Cap)
	if !okU || !okC || cap <= 0 {
		return WindowUsage{}, false
	}
	return WindowUsage{
		Name:        name,
		UsedPercent: roundPercent(used / cap * 100),
		ResetsAt:    l.ResetAt.value(),
	}, true
}

func buildCommandCodeStatus(st AccountStatus, d ccData) AccountStatus {
	st.Windows = nil
	st.Balance = ""

	if d.Limited == nil || *d.Limited {
		if w, ok := ccLimitWindow(d.FiveHour, "5 小时"); ok {
			st.Windows = append(st.Windows, w)
		}
		if w, ok := ccLimitWindow(d.Weekly, "每周"); ok {
			st.Windows = append(st.Windows, w)
		}
	}

	info, knownPlan := ccPlanOf(d.PlanID)
	if knownPlan {
		st.Plan = info.Name
	} else if d.PlanID != "" {
		st.Plan = d.PlanID
	} else {
		st.Plan = "Command Code"
	}
	if strings.EqualFold(d.Status, "canceled") || strings.EqualFold(d.Status, "incomplete_expired") {
		st.Plan = "无套餐"
	}

	left := d.MonthlyCredits + d.PurchasedCredits + d.FreeCredits
	if knownPlan && info.Monthly > 0 {
		if info.Units {
			pool := math.Max(info.Monthly, d.MonthlyCredits)
			spent := pool - d.MonthlyCredits
			uw := WindowUsage{
				Name:        "Credits",
				UsedPercent: roundPercent(spent / pool * 100),
				Display:     creditsDisplay(spent) + " / " + creditsDisplay(pool) + " credits",
				ResetsAt:    d.PeriodEnd,
			}
			st.Windows = insertCredits(st.Windows, uw)
			if extra := left - d.MonthlyCredits; extra > 0.005 {
				st.Balance = money(extra)
			}
		} else {
			pool := math.Max(info.Monthly, d.MonthlyCredits) + left - d.MonthlyCredits
			spent := pool - left
			uw := WindowUsage{
				Name:        "Credits",
				UsedPercent: roundPercent(spent / pool * 100),
				Display:     money(spent) + " / " + money(pool),
				ResetsAt:    d.PeriodEnd,
			}
			st.Windows = insertCredits(st.Windows, uw)
		}
	} else if d.TotalCost != nil {
		pool := *d.TotalCost + left
		pct := 100.0
		if pool > 0 {
			pct = *d.TotalCost / pool * 100
		}
		uw := WindowUsage{
			Name:        "Monthly",
			UsedPercent: roundPercent(pct),
			Display:     money(*d.TotalCost) + " / " + money(pool),
			ResetsAt:    d.PeriodEnd,
		}
		st.Windows = insertCredits(st.Windows, uw)
	} else if d.HasMonthly {
		st.Balance = money(left)
	}
	return st
}

// insertCredits puts the monthly credits window after the 5-hour window and
// before the weekly one, as magpie shows it.
func insertCredits(windows []WindowUsage, uw WindowUsage) []WindowUsage {
	if len(windows) >= 2 {
		out := make([]WindowUsage, 0, len(windows)+1)
		out = append(out, windows[0], uw)
		out = append(out, windows[1:]...)
		return out
	}
	return append(windows, uw)
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// ---- OpenDesign ------------------------------------------------------------

type odWindow struct {
	UsedCredits      *flexFloat `json:"usedCredits"`
	LimitCredits     *flexFloat `json:"limitCredits"`
	RemainingCredits *flexFloat `json:"remainingCredits"`
	DurationSeconds  flexFloat  `json:"durationSeconds"`
	ResetsAt         flexTime   `json:"resetsAt"`
}

type odPreflight struct {
	BalanceUsd *flexFloat `json:"balanceUsd"`
	CodingPlan *struct {
		Eligible *bool      `json:"eligible"`
		Windows  []odWindow `json:"windows"`
	} `json:"codingPlan"`
}

type odSummary struct {
	MembershipTier               string     `json:"membershipTier"`
	SubscriptionStatus           string     `json:"subscriptionStatus"`
	SubscriptionCurrentPeriodEnd flexTime   `json:"subscriptionCurrentPeriodEnd"`
	CreditPerUsd                 *flexFloat `json:"creditsPerUsd"`
	BalanceUsd                   *flexFloat `json:"balanceUsd"`
}

func openDesignNotConfigured() AccountStatus {
	return AccountStatus{
		NotConfigured: true,
		Hint:          "未找到 OpenDesign 登录。请登录 OpenDesign 桌面端（读取 ~/.amr/config.json），或在 ~/.config/coding-plan-usage/config.json 的 opendesign 数组里填写 controlKey 与 workspaceId。",
	}
}

func (c *UsageClient) fetchOpenDesignAccount(ctx context.Context, acc OpenDesignAccount) AccountStatus {
	st := AccountStatus{Label: strings.TrimSpace(acc.Name)}
	key := strings.TrimSpace(acc.ControlKey)
	if key == "" {
		st.NotConfigured = true
		st.Hint = "该账号的 controlKey 为空，请检查配置文件。"
		return st
	}
	if !strings.HasPrefix(key, "vela_ctrl_") && !strings.Contains(key, "ctrl") {
		// The control plane only takes the account's control key, not an
		// sk-amr runtime key.
		st.Error = "OpenDesign 需要账号登录的 controlKey (vela_ctrl_…)，API Key 无法读取 Design Plan 额度"
		return st
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	base := strings.TrimRight(c.OpenDesignBase, "/") + "/api/v1"
	headers := map[string]string{}
	wsID := strings.TrimSpace(acc.WorkspaceID)
	if wsID != "" {
		headers["x-vela-workspace-id"] = wsID
	}
	if wsID == "" {
		var cur struct {
			ActiveWorkspaceID string `json:"activeWorkspaceId"`
			WorkspaceID       string `json:"workspaceId"`
		}
		if _, err := c.getJSON(ctx, http.MethodGet, base+"/workspaces/current", key, headers, &cur); err != nil {
			code := statusOf(err)
			if code == http.StatusUnauthorized || code == http.StatusForbidden {
				st.Error = "OpenDesign 登录已失效，请重新登录 (HTTP " + fmt.Sprint(code) + ")"
			} else {
				st.Error = "OpenDesign 工作区读取失败: " + err.Error()
			}
			return st
		}
		wsID = firstNonEmpty(cur.ActiveWorkspaceID, cur.WorkspaceID)
		if wsID == "" {
			st.Error = "OpenDesign 账号没有可用工作区"
			return st
		}
	}
	headers["x-vela-workspace-id"] = wsID

	var pre odPreflight
	var sum odSummary
	var preErr, sumErr error
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, preErr = c.getJSON(ctx, http.MethodGet, base+"/workspaces/"+url.PathEscape(wsID)+"/billing/preflight", key, headers, &pre)
	}()
	go func() {
		defer wg.Done()
		_, sumErr = c.getJSON(ctx, http.MethodGet, base+"/billing/summary", key, headers, &sum)
	}()
	wg.Wait()

	if preErr != nil {
		code := statusOf(preErr)
		if code == http.StatusUnauthorized || code == http.StatusForbidden {
			st.Error = "OpenDesign 登录已失效，请重新登录 (HTTP " + fmt.Sprint(code) + ")"
		} else {
			st.Error = "OpenDesign Design Plan 读取失败: " + preErr.Error()
		}
		return st
	}
	if sumErr != nil {
		code := statusOf(sumErr)
		if code == http.StatusUnauthorized || code == http.StatusForbidden {
			st.Error = "OpenDesign 登录已失效，请重新登录 (HTTP " + fmt.Sprint(code) + ")"
			return st
		}
		st.Warning = "账单摘要读取失败: " + sumErr.Error()
	}

	tier := strings.TrimSpace(sum.MembershipTier)
	if tier != "" {
		st.Plan = "Design Plan " + strings.ToUpper(tier[:1]) + tier[1:]
	} else {
		st.Plan = "Open Design"
	}
	if strings.TrimSpace(sum.SubscriptionStatus) != "" {
		accountStatus := strings.TrimSpace(sum.SubscriptionStatus)
		if accountStatus != "active" {
			st.Warning = strings.TrimSpace(st.Warning + " 订阅状态: " + accountStatus)
		}
	}

	rate := 0.0
	if sum.CreditPerUsd != nil {
		rate = float64(*sum.CreditPerUsd)
	}
	if pre.CodingPlan != nil {
		eligible := pre.CodingPlan.Eligible == nil || *pre.CodingPlan.Eligible
		wins := append([]odWindow(nil), pre.CodingPlan.Windows...)
		sort.SliceStable(wins, func(i, j int) bool {
			return wins[i].DurationSeconds < wins[j].DurationSeconds
		})
		for _, w := range wins {
			used, okU := deref(w.UsedCredits)
			limit, okL := deref(w.LimitCredits)
			if !okU || !okL || limit <= 0 {
				continue
			}
			uw := WindowUsage{
				Name:        durationName(float64(w.DurationSeconds)),
				UsedPercent: roundPercent(used / limit * 100),
				ResetsAt:    w.ResetsAt.value(),
			}
			if rate > 0 {
				uw.Display = moneyPrecise(used/rate) + " / " + moneyPrecise(limit/rate)
			} else {
				uw.Display = creditsDisplay(used) + " / " + creditsDisplay(limit) + " credits"
			}
			st.Windows = append(st.Windows, uw)
		}
		if !eligible && len(st.Windows) == 0 {
			st.Warning = strings.TrimSpace(st.Warning + " 当前账号没有 Design Plan 额度，请求走钱包余额")
		}
	}
	switch {
	case pre.BalanceUsd != nil:
		st.Balance = money(float64(*pre.BalanceUsd))
	case sum.BalanceUsd != nil:
		st.Balance = money(float64(*sum.BalanceUsd))
	}
	return st
}

func durationName(seconds float64) string {
	s := int(math.Round(seconds))
	if s <= 0 {
		return "额度"
	}
	const hour = 3600
	const day = 24 * hour
	const week = 7 * day
	switch {
	case s%(7*day) == 0:
		return fmt.Sprintf("%d 天", s/(7*day)*7)
	case s%day == 0:
		return fmt.Sprintf("%d 天", s/day)
	case s%hour == 0:
		return fmt.Sprintf("%d 小时", s/hour)
	default:
		return fmt.Sprintf("%d 分钟", int(math.Round(seconds/60)))
	}
}
