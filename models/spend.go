package models

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"sync"
	"time"

	"shelley.exe.dev/db"
	"shelley.exe.dev/llm"
	"shelley.exe.dev/models/modelsdev"
)

// DailySpendLimitSettingKey names the server setting that caps a day's
// estimated model spend in US dollars. Empty means no limit.
const DailySpendLimitSettingKey = "daily_spend_limit_usd"

// dailySpendStateKey persists the running total for the server's local day.
const dailySpendStateKey = "internal.daily_spend"

// spendWarnFraction of the limit is where the warning starts.
const spendWarnFraction = 0.8

// SpendStatus is the day's estimated spend against the limit.
type SpendStatus struct {
	Day      string  `json:"day"` // the server's local date, YYYY-MM-DD
	SpentUSD float64 `json:"spent_usd"`
	LimitUSD float64 `json:"limit_usd"` // 0 means no limit
	// Level is "" below the warning, "warning" from 80 percent of the limit
	// and "limit" once it is reached.
	Level string `json:"level"`
}

// ParseSpendLimit reads the daily_spend_limit_usd setting: "" is no limit (0).
func ParseSpendLimit(value string) (float64, error) {
	if value == "" {
		return 0, nil
	}
	limit, err := strconv.ParseFloat(value, 64)
	if err != nil || limit <= 0 || math.IsInf(limit, 0) || math.IsNaN(limit) {
		return 0, fmt.Errorf("daily spend limit must be a positive number of US dollars, got %q", value)
	}
	return limit, nil
}

// SpendLimitError refuses a model request once the day's spend reached the limit.
type SpendLimitError struct {
	SpentUSD, LimitUSD float64
}

func (e *SpendLimitError) Error() string {
	return fmt.Sprintf("daily spend limit reached: an estimated $%.2f spent today of the $%.2f limit. "+
		"New model requests are refused until the limit is raised under Manage models or the day ends (server time)",
		e.SpentUSD, e.LimitUSD)
}

func (e *SpendLimitError) RequestErrorInfo() llm.RequestErrorInfo {
	return llm.RequestErrorInfo{Retryable: false}
}

type spendState struct {
	Day      string  `json:"day"`
	SpentUSD float64 `json:"spent_usd"`
}

// spendTracker keeps the day's running total in the settings table.
type spendTracker struct {
	mu       sync.Mutex
	db       *db.DB
	logger   interface{ Error(string, ...any) }
	now      func() time.Time
	state    spendState
	loaded   bool
	onChange func(SpendStatus)
}

func (t *spendTracker) today() string { return t.now().Format(time.DateOnly) }

// currentLocked is the persisted total for today, loading it once.
func (t *spendTracker) currentLocked(ctx context.Context) spendState {
	if !t.loaded {
		if raw, err := t.db.GetSetting(ctx, dailySpendStateKey); err == nil && raw != "" {
			if err := json.Unmarshal([]byte(raw), &t.state); err != nil {
				t.logger.Error("Unreadable daily spend total", "error", err)
			}
		}
		t.loaded = true
	}
	if day := t.today(); t.state.Day != day {
		t.state = spendState{Day: day}
	}
	return t.state
}

func (t *spendTracker) statusLocked(ctx context.Context) SpendStatus {
	state := t.currentLocked(ctx)
	status := SpendStatus{Day: state.Day, SpentUSD: state.SpentUSD}
	raw, err := t.db.GetSetting(ctx, DailySpendLimitSettingKey)
	if err != nil {
		t.logger.Error("Failed to read the daily spend limit", "error", err)
	}
	if limit, err := ParseSpendLimit(raw); err == nil {
		status.LimitUSD = limit
	}
	switch {
	case status.LimitUSD == 0:
	case status.SpentUSD >= status.LimitUSD:
		status.Level = "limit"
	case status.SpentUSD >= status.LimitUSD*spendWarnFraction:
		status.Level = "warning"
	}
	return status
}

func (t *spendTracker) status(ctx context.Context) SpendStatus {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.statusLocked(ctx)
}

// check refuses a new request once the limit is reached.
func (t *spendTracker) check(ctx context.Context) error {
	if s := t.status(ctx); s.Level == "limit" {
		return &SpendLimitError{SpentUSD: s.SpentUSD, LimitUSD: s.LimitUSD}
	}
	return nil
}

// add records one response's cost: the provider's reported cost, else the
// models.dev estimate for the model that served it.
func (t *spendTracker) add(ctx context.Context, usage llm.Usage, fallbackModel string) {
	usd := usage.CostUSD
	if usd <= 0 {
		model := usage.Model
		if model == "" {
			model = fallbackModel
		}
		if cost, ok := modelsdev.LookupCost(usage.URL, model); ok {
			usd = cost.Price(usage)
		}
	}
	if usd <= 0 {
		return
	}
	ctx = context.WithoutCancel(ctx)
	t.mu.Lock()
	t.currentLocked(ctx)
	t.state.SpentUSD += usd
	raw, _ := json.Marshal(t.state)
	if err := t.db.SetSetting(ctx, dailySpendStateKey, string(raw)); err != nil {
		t.logger.Error("Failed to save the daily spend total", "error", err)
	}
	status := t.statusLocked(ctx)
	notify := t.onChange
	t.mu.Unlock()
	if notify != nil {
		notify(status)
	}
}

// SpendStatus is today's estimated spend against the daily limit.
func (m *Manager) SpendStatus() SpendStatus {
	if m.spend == nil {
		return SpendStatus{}
	}
	return m.spend.status(context.Background())
}

// OnSpendChange sets the function told of each change to the day's spend.
func (m *Manager) OnSpendChange(fn func(SpendStatus)) {
	if m.spend == nil {
		return
	}
	m.spend.mu.Lock()
	m.spend.onChange = fn
	m.spend.mu.Unlock()
}
