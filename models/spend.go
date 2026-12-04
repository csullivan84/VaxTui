package models

import (
	"cmp"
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
	// Unpriced counts today's replies with no reported cost and no models.dev
	// price; they are not in SpentUSD.
	Unpriced int `json:"unpriced"`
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
	Unpriced int     `json:"unpriced,omitempty"`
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

// currentLocked is the persisted total for today, loading it once. rolled
// reports that a total from an earlier day was just dropped. A stored total
// that does not parse is logged and today starts from nothing, so a damaged
// row cannot refuse requests for good; the next reply rewrites it.
func (t *spendTracker) currentLocked(ctx context.Context) (state spendState, rolled bool, err error) {
	if !t.loaded {
		raw, err := t.db.GetSetting(ctx, dailySpendStateKey)
		if err != nil {
			return spendState{}, false, fmt.Errorf("read the daily spend total: %w", err)
		}
		if raw != "" {
			if err := json.Unmarshal([]byte(raw), &t.state); err != nil {
				t.logger.Error("Unreadable daily spend total; starting today from nothing", "error", err)
				t.state = spendState{}
			}
		}
		t.loaded = true
	}
	if day := t.today(); t.state.Day != day {
		rolled = t.state.Day != ""
		t.state = spendState{Day: day}
	}
	return t.state, rolled, nil
}

// statusLocked reads the limit first: with no limit set, a total that cannot
// be read is logged and never refuses a request.
func (t *spendTracker) statusLocked(ctx context.Context) (SpendStatus, bool, error) {
	raw, err := t.db.GetSetting(ctx, DailySpendLimitSettingKey)
	if err != nil {
		return SpendStatus{}, false, fmt.Errorf("read the daily spend limit: %w", err)
	}
	limit, err := ParseSpendLimit(raw)
	if err != nil {
		return SpendStatus{}, false, err
	}
	state, rolled, err := t.currentLocked(ctx)
	if err != nil {
		if limit > 0 {
			return SpendStatus{}, false, err
		}
		t.logger.Error("Failed to read the daily spend total", "error", err)
		return SpendStatus{Day: t.today()}, false, nil
	}
	status := SpendStatus{Day: state.Day, SpentUSD: state.SpentUSD, LimitUSD: limit, Unpriced: state.Unpriced}
	switch {
	case limit == 0:
	case state.SpentUSD >= limit:
		status.Level = "limit"
	case state.SpentUSD >= limit*spendWarnFraction:
		status.Level = "warning"
	}
	return status, rolled, nil
}

// status is today's spend; on a new day it also tells onChange, so a notice
// from yesterday goes away.
func (t *spendTracker) status(ctx context.Context) (SpendStatus, error) {
	t.mu.Lock()
	status, rolled, err := t.statusLocked(ctx)
	notify := t.onChange
	t.mu.Unlock()
	if err == nil && rolled && notify != nil {
		notify(status)
	}
	return status, err
}

// check refuses a new request once the limit is reached, and when the limit
// or the total cannot be read.
func (t *spendTracker) check(ctx context.Context) error {
	s, err := t.status(ctx)
	if err != nil {
		return fmt.Errorf("model request refused: the daily spend limit could not be checked: %w", err)
	}
	if s.Level == "limit" {
		return &SpendLimitError{SpentUSD: s.SpentUSD, LimitUSD: s.LimitUSD}
	}
	return nil
}

// add records one response's cost: the provider's reported cost, else the
// models.dev estimate for the model that served it (the route's wire model
// and base URL when the reply names none). A metered reply with neither is
// counted as unpriced.
func (t *spendTracker) add(ctx context.Context, usage llm.Usage, wireModel, baseURL string, metered bool) {
	usd := usage.CostUSD
	priced := usd > 0
	if !priced {
		if cost, ok := modelsdev.LookupCost(cmp.Or(usage.URL, baseURL), cmp.Or(usage.Model, wireModel)); ok {
			usd = cost.Price(usage)
			priced = true
		}
	}
	tokens := usage.InputTokens + usage.OutputTokens + usage.CacheReadInputTokens + usage.CacheCreationInputTokens
	if usd <= 0 && (priced || !metered || tokens == 0) {
		return
	}
	ctx = context.WithoutCancel(ctx)
	t.mu.Lock()
	if _, _, err := t.currentLocked(ctx); err != nil {
		t.mu.Unlock()
		t.logger.Error("Failed to count model spend", "error", err)
		return
	}
	if usd > 0 {
		t.state.SpentUSD += usd
	} else {
		t.state.Unpriced++
	}
	raw, _ := json.Marshal(t.state)
	if err := t.db.SetSetting(ctx, dailySpendStateKey, string(raw)); err != nil {
		t.logger.Error("Failed to save the daily spend total", "error", err)
	}
	status, _, err := t.statusLocked(ctx)
	notify := t.onChange
	t.mu.Unlock()
	if err != nil {
		t.logger.Error("Failed to read the daily spend limit", "error", err)
		return
	}
	if notify != nil {
		notify(status)
	}
}

// CheckSpend refuses a model call made outside the manager, as the manager
// refuses its own: at the limit, or when the limit cannot be checked.
func (m *Manager) CheckSpend(ctx context.Context) error {
	if m.spend == nil {
		return nil
	}
	return m.spend.check(ctx)
}

// SpendStatus is today's estimated spend against the daily limit.
func (m *Manager) SpendStatus() (SpendStatus, error) {
	if m.spend == nil {
		return SpendStatus{}, nil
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
