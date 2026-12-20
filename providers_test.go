package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestParseOpenCodeUsage(t *testing.T) {
	var body struct {
		Usage map[string]struct {
			Status   string     `json:"status"`
			Percent  *flexFloat `json:"percent"`
			ResetsAt flexTime   `json:"resetsAt"`
		} `json:"usage"`
	}
	raw := `{"usage":{
		"rolling":{"status":"ok","percent":32,"resetsAt":"2026-12-21T06:00:00Z"},
		"weekly":{"status":"ok","percent":0,"resetsAt":"2026-12-27T00:00:00Z"},
		"monthly":{"status":"rate-limited","percent":100,"resetsAt":"2027-01-01T00:00:00Z"}
	}}`
	if err := json.Unmarshal([]byte(raw), &body); err != nil {
		t.Fatal(err)
	}
	wins, err := parseOpenCodeUsage(body.Usage)
	if err != nil {
		t.Fatal(err)
	}
	if len(wins) != 3 {
		t.Fatalf("windows = %d, want 3", len(wins))
	}
	if wins[0].Name != "5 小时" || wins[0].UsedPercent != 32 || wins[0].ResetsAt.IsZero() {
		t.Errorf("rolling = %+v", wins[0])
	}
	// A 0% window has a placeholder reset time that must be dropped.
	if !wins[1].ResetsAt.IsZero() {
		t.Errorf("weekly 0%% kept reset %v", wins[1].ResetsAt)
	}
	if wins[2].UsedPercent != 100 || wins[2].ResetsAt.IsZero() {
		t.Errorf("monthly = %+v", wins[2])
	}
}

func TestParseOpenCodeUsageRejectsUnknownShape(t *testing.T) {
	_, err := parseOpenCodeUsage(nil)
	if err == nil {
		t.Fatal("expected an error for an empty usage object")
	}
}

func TestFetchOpenCode(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer oc-key" {
			t.Errorf("Authorization = %q", got)
		}
		fmt.Fprint(w, `{"usage":{"rolling":{"status":"ok","percent":32,"resetsAt":"2026-12-21T06:00:00Z"},"weekly":{"status":"ok","percent":45.5,"resetsAt":"2026-12-27T00:00:00Z"},"monthly":{"status":"ok","percent":12,"resetsAt":"2027-01-01T00:00:00Z"}}}`)
	}))
	defer srv.Close()
	c := &UsageClient{HTTP: srv.Client(), OpenCodeURL: srv.URL, CommandCodeBase: srv.URL, OpenDesignBase: srv.URL}
	st := c.fetchOpenCodeAccount(context.Background(), OpenCodeAccount{APIKey: "oc-key"})
	if st.Error != "" || st.NotConfigured {
		t.Fatalf("unexpected error: %+v", st)
	}
	if len(st.Windows) != 3 || st.Plan != "Go" {
		t.Fatalf("status = %+v", st)
	}
}

func TestFetchOpenCodeErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "no subscription", http.StatusForbidden)
	}))
	defer srv.Close()
	c := &UsageClient{HTTP: srv.Client(), OpenCodeURL: srv.URL}
	st := c.fetchOpenCodeAccount(context.Background(), OpenCodeAccount{APIKey: "k"})
	if !strings.Contains(st.Error, "没有 OpenCode Go 订阅") {
		t.Errorf("error = %q", st.Error)
	}

	st = c.fetchOpenCodeAccount(context.Background(), OpenCodeAccount{})
	if !st.NotConfigured || st.Hint == "" {
		t.Errorf("not configured = %+v", st)
	}
}

func TestFetchCommandCodeV1(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer cc-key" {
			t.Errorf("Authorization = %q", got)
		}
		switch r.URL.Path {
		case "/v1/billing/credits":
			fmt.Fprint(w, `{"credits":{"monthlyCredits":69.8033399,"purchasedCredits":0,"freeCredits":0},"windowLimits":{"limited":true,"fiveHour":{"used":2,"cap":14,"resetAt":1792149831000},"weekly":{"used":0.002814,"cap":35,"resetAt":1792149831000}}}`)
		case "/v1/billing/subscriptions":
			fmt.Fprint(w, `{"success":true,"data":{"status":"active","planId":"individual-goat","currentPeriodEnd":"2026-10-28T16:16:42.000Z","cancelAtPeriodEnd":false}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := &UsageClient{HTTP: srv.Client(), CommandCodeBase: srv.URL}
	st := c.fetchCommandCodeAccount(context.Background(), CommandCodeAccount{APIKey: "cc-key"})
	if st.Error != "" {
		t.Fatalf("error = %q", st.Error)
	}
	if st.Plan != "GOAT" {
		t.Errorf("plan = %q", st.Plan)
	}
	if len(st.Windows) != 3 {
		t.Fatalf("windows = %+v", st.Windows)
	}
	if st.Windows[0].Name != "5 小时" || st.Windows[0].UsedPercent != 14.3 {
		t.Errorf("5h window = %+v", st.Windows[0])
	}
	if st.Windows[1].Name != "Credits" || !strings.HasSuffix(st.Windows[1].Display, "/ 70 credits") {
		t.Errorf("credits window = %+v", st.Windows[1])
	}
	if st.Windows[2].Name != "每周" {
		t.Errorf("weekly window = %+v", st.Windows[2])
	}
	if got := resetText(time.UnixMilli(1792149831000).Add(-90*time.Minute), time.UnixMilli(1792149831000)); got != "1 小时 30 分钟后重置" {
		t.Errorf("reset text = %q", got)
	}
}

func TestFetchCommandCodeLegacyFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/billing/credits":
			http.NotFound(w, r)
		case "/alpha/whoami":
			if r.URL.Query().Get("limits") != "1" {
				t.Errorf("missing limits=1")
			}
			fmt.Fprint(w, `{"org":{"id":"org-1"}}`)
		case "/alpha/billing/credits":
			if r.URL.Query().Get("orgId") != "org-1" {
				t.Errorf("orgId = %q", r.URL.Query().Get("orgId"))
			}
			fmt.Fprint(w, `{"credits":{"monthlyCredits":20,"purchasedCredits":0,"freeCredits":0},"windowLimits":{"limited":false}}`)
		case "/alpha/billing/subscriptions":
			fmt.Fprint(w, `{"data":{"status":"active","planId":"individual-max","currentPeriodStart":"2026-09-01T00:00:00Z","currentPeriodEnd":"2026-10-01T00:00:00Z"}}`)
		case "/alpha/usage/summary":
			if r.URL.Query().Get("since") == "" || r.URL.Query().Get("orgId") != "org-1" {
				t.Errorf("summary query = %q", r.URL.RawQuery)
			}
			fmt.Fprint(w, `{"totalCost":30}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := &UsageClient{HTTP: srv.Client(), CommandCodeBase: srv.URL}
	st := c.fetchCommandCodeAccount(context.Background(), CommandCodeAccount{APIKey: "k"})
	if st.Error != "" {
		t.Fatalf("error = %q", st.Error)
	}
	if st.Plan != "Max" {
		t.Errorf("plan = %q", st.Plan)
	}
	// limited=false hides the 5h/weekly windows; the monthly money window stays.
	if len(st.Windows) != 1 || st.Windows[0].Name != "Credits" || st.Windows[0].UsedPercent != 86.7 {
		t.Errorf("windows = %+v", st.Windows)
	}
	if st.Windows[0].Display != "$130.00 / $150.00" {
		t.Errorf("display = %q", st.Windows[0].Display)
	}
}

func TestFetchCommandCodeUnauthorized(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "invalid key", http.StatusUnauthorized)
	}))
	defer srv.Close()
	c := &UsageClient{HTTP: srv.Client(), CommandCodeBase: srv.URL}
	st := c.fetchCommandCodeAccount(context.Background(), CommandCodeAccount{APIKey: "bad"})
	if !strings.Contains(st.Error, "401") {
		t.Errorf("error = %q", st.Error)
	}
}

func TestFetchOpenDesign(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer vela_ctrl_test" {
			t.Errorf("Authorization = %q", got)
		}
		switch r.URL.Path {
		case "/api/v1/workspaces/current":
			fmt.Fprint(w, `{"activeWorkspaceId":"ws-1","workspaceId":"ws-2"}`)
		case "/api/v1/workspaces/ws-1/billing/preflight":
			if got := r.Header.Get("x-vela-workspace-id"); got != "ws-1" {
				t.Errorf("workspace header = %q", got)
			}
			fmt.Fprint(w, `{"balanceUsd":12.5,"codingPlan":{"eligible":true,"windows":[
				{"usedCredits":"150000","limitCredits":"300000","remainingCredits":"150000","durationSeconds":604800,"resetsAt":"2026-12-28T00:00:00Z"},
				{"usedCredits":"10000","limitCredits":"50000","remainingCredits":"40000","durationSeconds":18000,"resetsAt":"2026-12-21T08:00:00Z"}
			]}}`)
		case "/api/v1/billing/summary":
			fmt.Fprint(w, `{"membershipTier":"pro","subscriptionStatus":"active","creditsPerUsd":10000,"balanceUsd":12.5,"subscriptionCurrentPeriodEnd":"2027-01-01T00:00:00Z"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := &UsageClient{HTTP: srv.Client(), OpenDesignBase: srv.URL}
	st := c.fetchOpenDesignAccount(context.Background(), OpenDesignAccount{ControlKey: "vela_ctrl_test"})
	if st.Error != "" {
		t.Fatalf("error = %q", st.Error)
	}
	if st.Plan != "Design Plan Pro" {
		t.Errorf("plan = %q", st.Plan)
	}
	if len(st.Windows) != 2 {
		t.Fatalf("windows = %+v", st.Windows)
	}
	// Sorted shortest first: 5h then 7 days.
	if st.Windows[0].Name != "5 小时" || st.Windows[0].UsedPercent != 20 || st.Windows[0].Display != "$1.00 / $5.00" {
		t.Errorf("first window = %+v", st.Windows[0])
	}
	if st.Windows[1].Name != "7 天" || st.Windows[1].UsedPercent != 50 {
		t.Errorf("second window = %+v", st.Windows[1])
	}
	if st.Balance != "$12.50" {
		t.Errorf("balance = %q", st.Balance)
	}
}

func TestFetchOpenDesignNoPlan(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/workspaces/ws-9/billing/preflight":
			fmt.Fprint(w, `{"balanceUsd":3,"codingPlan":{"eligible":false,"windows":[]}}`)
		case "/api/v1/billing/summary":
			fmt.Fprint(w, `{"membershipTier":"free","subscriptionStatus":"active","creditsPerUsd":10000,"balanceUsd":3}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := &UsageClient{HTTP: srv.Client(), OpenDesignBase: srv.URL}
	st := c.fetchOpenDesignAccount(context.Background(), OpenDesignAccount{ControlKey: "vela_ctrl_x", WorkspaceID: "ws-9"})
	if st.Error != "" {
		t.Fatalf("unexpected error %q", st.Error)
	}
	if len(st.Windows) != 0 || !strings.Contains(st.Warning, "没有 Design Plan 额度") {
		t.Errorf("status = %+v", st)
	}
	if st.Balance != "$3.00" {
		t.Errorf("balance = %q", st.Balance)
	}
}

func TestFetchOpenDesignRejectsRuntimeKey(t *testing.T) {
	c := &UsageClient{HTTP: http.DefaultClient, OpenDesignBase: "http://127.0.0.1:1"}
	st := c.fetchOpenDesignAccount(context.Background(), OpenDesignAccount{ControlKey: "sk-amr-runtime"})
	if !strings.Contains(st.Error, "controlKey") {
		t.Errorf("error = %q", st.Error)
	}
}

func TestDurationName(t *testing.T) {
	cases := map[float64]string{18000: "5 小时", 604800: "7 天", 86400: "1 天", 900: "15 分钟"}
	for in, want := range cases {
		if got := durationName(in); got != want {
			t.Errorf("durationName(%v) = %q, want %q", in, got, want)
		}
	}
}

func TestFormatting(t *testing.T) {
	if got := percentText(32); got != "32%" {
		t.Errorf("percentText = %q", got)
	}
	if got := percentText(32.45); got != "32.5%" {
		t.Errorf("percentText = %q", got)
	}
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	if got := resetText(now, now.Add(26*time.Hour+30*time.Minute)); got != "1 天 2 小时后重置" {
		t.Errorf("reset = %q", got)
	}
	if got := resetText(now, now.Add(-time.Minute)); got != "即将重置" {
		t.Errorf("reset past = %q", got)
	}
}

func TestFetchAllProviders(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Host == "" && r.URL.Path == "/opencode/usage":
			fmt.Fprint(w, `{"usage":{"rolling":{"status":"ok","percent":10,"resetsAt":"2026-12-21T06:00:00Z"}}}`)
		case r.URL.Path == "/api/v1/workspaces/ws-all/billing/preflight":
			fmt.Fprint(w, `{"balanceUsd":1,"codingPlan":{"eligible":true,"windows":[{"usedCredits":1,"limitCredits":4,"durationSeconds":18000,"resetsAt":"2026-12-21T08:00:00Z"}]}}`)
		case r.URL.Path == "/api/v1/billing/summary":
			fmt.Fprint(w, `{"membershipTier":"go","subscriptionStatus":"active","creditsPerUsd":10000}`)
		case r.URL.Path == "/v1/billing/credits":
			fmt.Fprint(w, `{"credits":{"monthlyCredits":9,"purchasedCredits":0,"freeCredits":0},"windowLimits":{"limited":true,"fiveHour":{"used":1,"cap":5,"resetAt":1792149831000}}}`)
		case r.URL.Path == "/v1/billing/subscriptions":
			fmt.Fprint(w, `{"success":true,"data":{"status":"active","planId":"individual-go","currentPeriodEnd":"2026-10-01T00:00:00Z"}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := &UsageClient{
		HTTP:            srv.Client(),
		OpenCodeURL:     srv.URL + "/opencode/usage",
		CommandCodeBase: srv.URL,
		OpenDesignBase:  srv.URL,
	}
	out := c.Fetch(context.Background(), Config{
		OpenCodeAccounts:    []OpenCodeAccount{{APIKey: "oc"}},
		OpenDesignAccounts:  []OpenDesignAccount{{ControlKey: "vela_ctrl_all", WorkspaceID: "ws-all"}},
		CommandCodeAccounts: []CommandCodeAccount{{APIKey: "cc"}},
	})
	if len(out) != 3 {
		t.Fatalf("results = %d", len(out))
	}
	if out[0].ID != "opencode" || out[1].ID != "opendesign" || out[2].ID != "commandcode" {
		t.Errorf("order = %s, %s, %s", out[0].ID, out[1].ID, out[2].ID)
	}
	for _, st := range out {
		if len(st.Accounts) != 1 {
			t.Fatalf("%s accounts = %d", st.ID, len(st.Accounts))
		}
		acc := st.Accounts[0]
		if acc.Error != "" {
			t.Errorf("%s error: %s", st.ID, acc.Error)
		}
		if len(acc.Windows) == 0 {
			t.Errorf("%s has no windows", st.ID)
		}
		if st.Updated.IsZero() {
			t.Errorf("%s has no timestamp", st.ID)
		}
	}
}

func TestFetchMultipleAccountsPerProvider(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		switch r.URL.Path {
		case "/opencode/usage":
			switch auth {
			case "Bearer oc-a":
				fmt.Fprint(w, `{"usage":{"rolling":{"status":"ok","percent":11,"resetsAt":"2026-12-21T06:00:00Z"}}}`)
			case "Bearer oc-b":
				fmt.Fprint(w, `{"usage":{"rolling":{"status":"ok","percent":66,"resetsAt":"2026-12-21T06:00:00Z"}}}`)
			default:
				http.Error(w, "bad key", http.StatusUnauthorized)
			}
		case "/api/v1/workspaces/ws-a/billing/preflight":
			fmt.Fprint(w, `{"balanceUsd":1,"codingPlan":{"eligible":true,"windows":[{"usedCredits":1,"limitCredits":4,"durationSeconds":18000,"resetsAt":"2026-12-21T08:00:00Z"}]}}`)
		case "/api/v1/workspaces/ws-b/billing/preflight":
			fmt.Fprint(w, `{"balanceUsd":2,"codingPlan":{"eligible":true,"windows":[{"usedCredits":3,"limitCredits":4,"durationSeconds":18000,"resetsAt":"2026-12-21T08:00:00Z"}]}}`)
		case "/api/v1/billing/summary":
			fmt.Fprint(w, `{"membershipTier":"pro","subscriptionStatus":"active","creditsPerUsd":10000}`)
		case "/v1/billing/credits":
			switch auth {
			case "Bearer cc-a":
				fmt.Fprint(w, `{"credits":{"monthlyCredits":9,"purchasedCredits":0,"freeCredits":0},"windowLimits":{"limited":true,"fiveHour":{"used":1,"cap":5,"resetAt":1792149831000}}}`)
			case "Bearer cc-b":
				fmt.Fprint(w, `{"credits":{"monthlyCredits":4,"purchasedCredits":0,"freeCredits":0},"windowLimits":{"limited":true,"fiveHour":{"used":4,"cap":5,"resetAt":1792149831000}}}`)
			default:
				http.Error(w, "bad key", http.StatusUnauthorized)
			}
		case "/v1/billing/subscriptions":
			fmt.Fprint(w, `{"success":true,"data":{"status":"active","planId":"individual-go","currentPeriodEnd":"2026-10-01T00:00:00Z"}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := &UsageClient{
		HTTP:            srv.Client(),
		OpenCodeURL:     srv.URL + "/opencode/usage",
		CommandCodeBase: srv.URL,
		OpenDesignBase:  srv.URL,
	}
	out := c.Fetch(context.Background(), Config{
		OpenCodeAccounts: []OpenCodeAccount{{Name: "个人", APIKey: "oc-a"}, {APIKey: "oc-b"}},
		OpenDesignAccounts: []OpenDesignAccount{
			{Name: "工作区 A", ControlKey: "vela_ctrl_1", WorkspaceID: "ws-a"},
			{Name: "工作区 B", ControlKey: "vela_ctrl_1", WorkspaceID: "ws-b"},
		},
		CommandCodeAccounts: []CommandCodeAccount{{Name: "主号", APIKey: "cc-a"}, {Name: "小号", APIKey: "cc-b"}},
	})
	if len(out) != 3 {
		t.Fatalf("providers = %d", len(out))
	}
	for _, st := range out {
		if len(st.Accounts) != 2 {
			t.Fatalf("%s accounts = %d (%+v)", st.ID, len(st.Accounts), st.Accounts)
		}
		for _, acc := range st.Accounts {
			if acc.Error != "" {
				t.Errorf("%s/%s error: %s", st.ID, acc.Label, acc.Error)
			}
		}
	}
	if out[0].Accounts[0].Label != "个人" || out[0].Accounts[1].Label != "账号 2" {
		t.Errorf("opencode labels = %q, %q", out[0].Accounts[0].Label, out[0].Accounts[1].Label)
	}
	if out[0].Accounts[0].Windows[0].UsedPercent != 11 || out[0].Accounts[1].Windows[0].UsedPercent != 66 {
		t.Errorf("opencode percents = %+v / %+v", out[0].Accounts[0].Windows, out[0].Accounts[1].Windows)
	}
	// The tray summary follows the account closest to its limit.
	if pct, ok := maxUsed(out[0]); !ok || pct != 66 {
		t.Errorf("maxUsed = %v, %v", pct, ok)
	}
	if out[1].Accounts[0].Windows[0].UsedPercent != 25 || out[1].Accounts[1].Windows[0].UsedPercent != 75 {
		t.Errorf("opendesign percents = %+v / %+v", out[1].Accounts[0].Windows, out[1].Accounts[1].Windows)
	}
	if out[2].Accounts[0].Windows[0].UsedPercent != 20 || out[2].Accounts[1].Windows[0].UsedPercent != 80 {
		t.Errorf("commandcode percents = %+v / %+v", out[2].Accounts[0].Windows, out[2].Accounts[1].Windows)
	}
}
