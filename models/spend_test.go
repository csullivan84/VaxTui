package models

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"shelley.exe.dev/db"
	"shelley.exe.dev/llm"
)

// costService answers every request with the given usage.
type costService struct {
	recordingService
	usage llm.Usage
	model string
}

func (s *costService) Do(ctx context.Context, req *llm.Request) (*llm.Response, error) {
	s.calls++
	return &llm.Response{Model: s.model, Usage: s.usage}, nil
}

func newSpendManager(t *testing.T, database *db.DB, svc llm.Service) *Manager {
	t.Helper()
	manager, err := NewManager(&Config{DB: database, Models: []Built{{ID: "metered", Provider: ProviderAnthropic, Service: svc}}})
	if err != nil {
		t.Fatal(err)
	}
	return manager
}

func newSpendDB(t *testing.T) *db.DB {
	t.Helper()
	database, err := db.New(db.Config{DSN: t.TempDir() + "/test.db"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	if err := database.Migrate(t.Context()); err != nil {
		t.Fatal(err)
	}
	return database
}

func request(t *testing.T, manager *Manager) error {
	t.Helper()
	svc, err := manager.GetService("metered")
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.Do(t.Context(), &llm.Request{})
	return err
}

// Reaching the limit refuses every new request with a non-retryable error
// until the limit is raised or the server's day ends; crossing 80 percent
// and the limit are each published once.
func TestDailySpendLimitRefusesRequestsAtTheLimit(t *testing.T) {
	database := newSpendDB(t)
	svc := &costService{usage: llm.Usage{CostUSD: 4}}
	manager := newSpendManager(t, database, svc)
	now := time.Date(2026, 12, 4, 9, 0, 0, 0, time.Local)
	manager.spend.now = func() time.Time { return now }
	var levels []string
	manager.OnSpendChange(func(s SpendStatus) { levels = append(levels, s.Level) })
	if err := database.SetSetting(t.Context(), DailySpendLimitSettingKey, "10"); err != nil {
		t.Fatal(err)
	}

	for range 3 {
		if err := request(t, manager); err != nil {
			t.Fatal(err)
		}
	}
	if got := strings.Join(levels, ","); got != ",warning,limit" {
		t.Fatalf("published levels = %q, want \",warning,limit\"", got)
	}
	err := request(t, manager)
	var limitErr *SpendLimitError
	if !errors.As(err, &limitErr) || svc.calls != 3 {
		t.Fatalf("request at the limit: err = %v, calls = %d; want a SpendLimitError and no call", err, svc.calls)
	}
	if info, ok := llm.RequestErrorInfoFromError(err); !ok || info.Retryable {
		t.Fatalf("limit error must be non-retryable: %+v %v", info, ok)
	}
	if !strings.Contains(err.Error(), "estimated $12.00") || !strings.Contains(err.Error(), "$10.00") {
		t.Fatalf("limit error = %q, want the estimated spend and the limit", err)
	}

	// The status survives a restart.
	restarted := newSpendManager(t, database, svc)
	restarted.spend.now = manager.spend.now
	if s, _ := restarted.SpendStatus(); s.SpentUSD != 12 || s.LimitUSD != 10 || s.Level != "limit" {
		t.Fatalf("status after restart = %+v", s)
	}

	// Raising the limit lets requests through again.
	if err := database.SetSetting(t.Context(), DailySpendLimitSettingKey, "20"); err != nil {
		t.Fatal(err)
	}
	if err := request(t, manager); err != nil {
		t.Fatalf("after raising the limit: %v", err)
	}

	// A new day starts from nothing.
	if err := database.SetSetting(t.Context(), DailySpendLimitSettingKey, "10"); err != nil {
		t.Fatal(err)
	}
	if err := request(t, manager); err == nil {
		t.Fatal("request over the lowered limit went through")
	}
	now = now.Add(24 * time.Hour)
	// The first look on a new day publishes it, so yesterday's notice clears.
	published := len(levels)
	if _, err := manager.SpendStatus(); err != nil || len(levels) != published+1 || levels[published] != "" {
		t.Fatalf("new day not published: err = %v, levels = %v", err, levels)
	}
	if err := request(t, manager); err != nil {
		t.Fatalf("on a new day: %v", err)
	}
	if s, _ := manager.SpendStatus(); s.SpentUSD != 4 || s.Day != "2026-12-05" {
		t.Fatalf("new day status = %+v", s)
	}
}

// Without a reported cost the served model's models.dev price is used, and
// an empty limit means no limit.
func TestDailySpendEstimatesUnreportedCost(t *testing.T) {
	database := newSpendDB(t)
	svc := &costService{model: "claude-sonnet-4-5-20250929", usage: llm.Usage{InputTokens: 1_000_000, OutputTokens: 100_000}}
	manager := newSpendManager(t, database, svc)
	for range 2 {
		if err := request(t, manager); err != nil {
			t.Fatal(err)
		}
	}
	// $3 input + $1.50 output per call.
	if s, _ := manager.SpendStatus(); s.SpentUSD < 8.99 || s.SpentUSD > 9.01 || s.LimitUSD != 0 || s.Level != "" {
		t.Fatalf("status = %+v, want an estimated $9.00 and no limit", s)
	}
}

// When the limit cannot be read, requests are refused rather than let
// through unmetered.
func TestDailySpendRefusesWhenTheLimitCannotBeRead(t *testing.T) {
	database := newSpendDB(t)
	svc := &costService{usage: llm.Usage{CostUSD: 1}}
	manager := newSpendManager(t, database, svc)
	if err := database.Close(); err != nil {
		t.Fatal(err)
	}
	if err := request(t, manager); err == nil || svc.calls != 0 {
		t.Fatalf("request with an unreadable limit: err = %v, calls = %d; want refused", err, svc.calls)
	}
}

// A stored total that does not parse never refuses requests: with no limit
// set they go through, and with a limit the day starts again from nothing.
func TestDailySpendStartsFreshFromAnUnreadableTotal(t *testing.T) {
	for _, limit := range []string{"", "10"} {
		t.Run("limit "+limit, func(t *testing.T) {
			database := newSpendDB(t)
			if err := database.SetSetting(t.Context(), dailySpendStateKey, `{"day":`); err != nil {
				t.Fatal(err)
			}
			if err := database.SetSetting(t.Context(), DailySpendLimitSettingKey, limit); err != nil {
				t.Fatal(err)
			}
			svc := &costService{usage: llm.Usage{CostUSD: 1}}
			manager := newSpendManager(t, database, svc)
			if err := request(t, manager); err != nil || svc.calls != 1 {
				t.Fatalf("request with a damaged total: err = %v, calls = %d", err, svc.calls)
			}
			if s, err := manager.SpendStatus(); err != nil || s.SpentUSD != 1 {
				t.Fatalf("status = %+v, %v; want $1 counted from nothing", s, err)
			}
		})
	}
}

// A metered reply with no reported cost and no models.dev price is counted
// as unpriced rather than silently as $0; the built-in test model is not.
func TestDailySpendCountsUnpricedReplies(t *testing.T) {
	database := newSpendDB(t)
	svc := &costService{model: "house-model-nobody-prices", usage: llm.Usage{InputTokens: 1000, OutputTokens: 10}}
	manager, err := NewManager(&Config{DB: database, Models: []Built{
		{ID: "metered", Provider: ProviderAnthropic, Service: svc},
		{ID: "builtin", Provider: ProviderBuiltIn, Service: svc},
	}})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"metered", "metered", "builtin"} {
		s, err := manager.GetService(id)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Do(t.Context(), &llm.Request{}); err != nil {
			t.Fatal(err)
		}
	}
	if s, _ := manager.SpendStatus(); s.SpentUSD != 0 || s.Unpriced != 2 {
		t.Fatalf("status = %+v, want $0 and 2 unpriced replies", s)
	}
}

// CheckSpend refuses a call made outside the manager at the limit and when
// the limit cannot be read, and lets it through otherwise.
func TestCheckSpend(t *testing.T) {
	database := newSpendDB(t)
	manager := newSpendManager(t, database, &costService{})
	if err := manager.CheckSpend(t.Context()); err != nil {
		t.Fatalf("no limit: %v", err)
	}
	today := time.Now().Format(time.DateOnly)
	if err := database.SetSetting(t.Context(), dailySpendStateKey, `{"day":"`+today+`","spent_usd":11}`); err != nil {
		t.Fatal(err)
	}
	if err := database.SetSetting(t.Context(), DailySpendLimitSettingKey, "10"); err != nil {
		t.Fatal(err)
	}
	var limitErr *SpendLimitError
	if err := newSpendManager(t, database, &costService{}).CheckSpend(t.Context()); !errors.As(err, &limitErr) {
		t.Fatalf("at the limit: %v, want a SpendLimitError", err)
	}
	if err := database.Close(); err != nil {
		t.Fatal(err)
	}
	if err := manager.CheckSpend(t.Context()); err == nil {
		t.Fatal("unreadable limit: want refused")
	}
}
