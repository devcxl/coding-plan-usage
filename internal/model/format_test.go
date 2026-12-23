package model

import (
	"testing"
	"time"
)

func TestFormatting(t *testing.T) {
	if got := PercentText(32); got != "32%" {
		t.Errorf("PercentText = %q", got)
	}
	if got := PercentText(32.45); got != "32.5%" {
		t.Errorf("PercentText = %q", got)
	}
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	if got := ResetText(now, now.Add(26*time.Hour+30*time.Minute)); got != "1 天 2 小时后重置" {
		t.Errorf("reset = %q", got)
	}
	if got := ResetText(now, now.Add(-time.Minute)); got != "即将重置" {
		t.Errorf("reset past = %q", got)
	}
}
