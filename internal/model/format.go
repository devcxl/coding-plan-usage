package model

import (
	"fmt"
	"math"
	"time"
)

// PercentText formats a usage percentage, rounding near-whole values.
func PercentText(p float64) string {
	if math.IsNaN(p) || math.IsInf(p, 0) {
		return "—"
	}
	rounded := math.Round(p)
	if math.Abs(p-rounded) < 0.05 {
		return fmt.Sprintf("%.0f%%", rounded)
	}
	return fmt.Sprintf("%.1f%%", p)
}

// ResetText formats the duration until a quota window resets.
func ResetText(now, resetAt time.Time) string {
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

// MaxUsed returns the highest used percentage among all windows of all
// accounts of a provider. The tray shows each provider once, so its bar and
// summary follow the account closest to its limit.
func MaxUsed(st ProviderStatus) (float64, bool) {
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
