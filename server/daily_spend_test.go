package server

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"shelley.exe.dev/claudetool"
	"shelley.exe.dev/db"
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

// newLimitReachedServer is a server whose model manager has already spent
// past today's limit.
func newLimitReachedServer(t *testing.T) (*Server, *db.DB) {
	t.Helper()
	database, cleanup := setupTestDB(t)
	t.Cleanup(cleanup)
	today := time.Now().Format(time.DateOnly)
	if err := database.SetSetting(t.Context(), "internal.daily_spend", `{"day":"`+today+`","spent_usd":10.5}`); err != nil {
		t.Fatal(err)
	}
	if err := database.SetSetting(t.Context(), models.DailySpendLimitSettingKey, "10"); err != nil {
		t.Fatal(err)
	}
	mgr, err := models.NewManager(&models.Config{DB: database, Models: []models.Built{{
		ID: "predictable", Provider: models.ProviderBuiltIn, Source: "test", Service: predictable.NewService(),
	}}})
	if err != nil {
		t.Fatal(err)
	}
	server := NewServer(database, mgr, claudetool.ToolSetConfig{}, slog.New(slog.DiscardHandler), true, "predictable", "")
	server.hooksDir = t.TempDir()
	return server, database
}

// At the limit a turn ends at once with one error that says why and offers
// no retry, and a goal pauses instead of trying again.
func TestDailySpendLimitStopsTurnsAndGoals(t *testing.T) {
	server, database := newLimitReachedServer(t)
	id := newGoalConversation(t, database)
	postChatMessage(t, server, id, "hello")
	waitFor(t, 10*time.Second, func() bool {
		messages, _ := database.ListMessages(t.Context(), id)
		return len(messages) > 0 && messages[len(messages)-1].Type == string(db.MessageTypeError)
	})
	waitForIdle(t, server, id)
	messages, err := database.ListMessages(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	var errorRows []string
	for _, m := range messages {
		if m.Type != string(db.MessageTypeError) {
			continue
		}
		var data map[string]any
		if m.UserData != nil {
			json.Unmarshal([]byte(*m.UserData), &data)
		}
		if retryable, _ := data["retryable"].(bool); retryable {
			t.Fatalf("limit error offers a retry: %v", data)
		}
		text, _ := json.Marshal(m.LlmData)
		errorRows = append(errorRows, string(text))
	}
	if len(errorRows) != 1 || !strings.Contains(errorRows[0], "daily spend limit reached") || !strings.Contains(errorRows[0], "$10.50") {
		t.Fatalf("error rows = %v, want one naming the limit", errorRows)
	}

	goalID := newGoalConversation(t, database)
	postChatMessage(t, server, goalID, "/goal finish the work")
	g := waitForGoal(t, database, goalID, func(g *db.Goal) bool { return g.Status != db.GoalActive })
	if g.Status != db.GoalPaused {
		t.Fatalf("goal at the limit = %+v, want paused", g)
	}
	waitForGoalSettled(t, server, goalID)
	messages, err = database.ListMessages(t.Context(), goalID)
	if err != nil {
		t.Fatal(err)
	}
	errors := 0
	for _, m := range messages {
		if m.Type == string(db.MessageTypeError) {
			errors++
		}
	}
	if errors != 1 {
		t.Fatalf("goal at the limit wrote %d error rows, want 1", errors)
	}
}
