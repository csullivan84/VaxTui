package server

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"shelley.exe.dev/claudetool"
	"shelley.exe.dev/llm/predictable"
	"shelley.exe.dev/models"
)

// The limit takes a positive number of dollars or empty (no limit); a change
// reaches every open page at once, with today's estimated spend.
func TestDailySpendLimitSetting(t *testing.T) {
	database, cleanup := setupTestDB(t)
	t.Cleanup(cleanup)
	mgr, err := models.NewManager(&models.Config{DB: database, Models: []models.Built{{
		ID: "predictable", Provider: models.ProviderBuiltIn, Source: "test", Service: predictable.NewService(),
	}}})
	if err != nil {
		t.Fatal(err)
	}
	server := NewServer(database, mgr, claudetool.ToolSetConfig{}, slog.New(slog.DiscardHandler), true, "predictable", "")

	for _, bad := range []string{"ten", "-1", "0", "NaN"} {
		if w := setSetting(t, server, models.DailySpendLimitSettingKey, bad); w.Code != http.StatusBadRequest {
			t.Fatalf("limit %q: status %d, want 400", bad, w.Code)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	next := server.streamPub.Subscribe(ctx, -1)
	if w := setSetting(t, server, models.DailySpendLimitSettingKey, "12.5"); w.Code != http.StatusOK {
		t.Fatalf("limit 12.5: status %d %s", w.Code, w.Body.String())
	}
	for {
		frame, ok := next()
		if !ok {
			t.Fatal("the new limit never reached the stream")
		}
		if frame.DailySpend != nil {
			if frame.DailySpend.LimitUSD != 12.5 || frame.DailySpend.Day != time.Now().Format(time.DateOnly) {
				t.Fatalf("streamed status = %+v", frame.DailySpend)
			}
			break
		}
	}
	w := httptest.NewRecorder()
	server.handleGetDailySpend(w, httptest.NewRequest(http.MethodGet, "/api/daily-spend", nil))
	var status models.SpendStatus
	if err := json.Unmarshal(w.Body.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	if status.LimitUSD != 12.5 || status.SpentUSD != 0 || status.Level != "" {
		t.Fatalf("daily spend = %+v", status)
	}
	if w := setSetting(t, server, models.DailySpendLimitSettingKey, ""); w.Code != http.StatusOK {
		t.Fatalf("no limit: status %d", w.Code)
	}
}
