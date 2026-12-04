package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"shelley.exe.dev/db"
	"shelley.exe.dev/models"
)

// cheapModelLLM offers a second model, "cheap", next to predictable.
type cheapModelLLM struct{ testLLMManager }

func (m *cheapModelLLM) HasModel(id string) bool      { return id == "predictable" || id == "cheap" }
func (m *cheapModelLLM) GetAvailableModels() []string { return []string{"predictable", "cheap"} }
func (m *cheapModelLLM) GetModelInfo(id string) *models.ModelInfo {
	if id == "cheap" {
		return &models.ModelInfo{DisplayName: "Cheap Model"}
	}
	return nil
}

func newCheapModelServer(t *testing.T) (*Server, *db.DB) {
	t.Helper()
	server, database, ps := newTestServer(t)
	server.llmManager = &cheapModelLLM{testLLMManager{service: ps}}
	return server, database
}

func setSetting(t *testing.T, s *Server, key, value string) *httptest.ResponseRecorder {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"key": key, "value": value})
	w := httptest.NewRecorder()
	s.handleSetSetting(w, httptest.NewRequest(http.MethodPost, "/api/settings", strings.NewReader(string(body))))
	return w
}

// The setting takes an available model or empty (automatic), nothing else.
func TestBackgroundModelSettingAcceptsOnlyAvailableModels(t *testing.T) {
	t.Parallel()
	server, database := newCheapModelServer(t)
	if w := setSetting(t, server, models.BackgroundModelSettingKey, "no-such-model"); w.Code != http.StatusBadRequest {
		t.Fatalf("unknown model: status %d, want 400", w.Code)
	}
	if w := setSetting(t, server, models.BackgroundModelSettingKey, "cheap"); w.Code != http.StatusOK {
		t.Fatalf("cheap: status %d %s", w.Code, w.Body.String())
	}
	if v, _ := database.GetSetting(t.Context(), models.BackgroundModelSettingKey); v != "cheap" {
		t.Fatalf("stored %q, want cheap", v)
	}
	w := httptest.NewRecorder()
	server.handleGetBackgroundModel(w, httptest.NewRequest(http.MethodGet, "/api/background-model?model=predictable", nil))
	var got backgroundModelResponse
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Model != "cheap" || got.ModelDisplayName != "Cheap Model" || got.Automatic != "predictable" {
		t.Fatalf("background model = %+v", got)
	}
	if w := setSetting(t, server, models.BackgroundModelSettingKey, ""); w.Code != http.StatusOK {
		t.Fatalf("automatic: status %d", w.Code)
	}
}

// With a background model set, the goal reviewer runs on it while the goal's
// own turns stay on the conversation's model.
func TestGoalReviewerUsesTheBackgroundModel(t *testing.T) {
	t.Parallel()
	server, database := newCheapModelServer(t)
	if err := database.SetSetting(t.Context(), models.BackgroundModelSettingKey, "cheap"); err != nil {
		t.Fatal(err)
	}
	id := newGoalConversation(t, database)
	postChatMessage(t, server, id, "/goal goal_done: the tests pass")
	waitForGoal(t, database, id, func(g *db.Goal) bool { return g.Status == db.GoalDone })
	waitForGoalSettled(t, server, id)
	waitForIdle(t, server, id)
	children, err := database.GetSubagents(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	if len(children) != 1 || children[0].Model == nil || *children[0].Model != "cheap" {
		t.Fatalf("reviewer children = %+v, want one on cheap", children)
	}
	parent, err := database.GetConversationByID(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	if parent.Model == nil || *parent.Model != "predictable" {
		t.Fatalf("goal conversation model = %v, want predictable", parent.Model)
	}
}

// A bare /goal during a check on the background model names that model.
func TestGoalStatusNamesTheReviewerModel(t *testing.T) {
	g := &db.Goal{Objective: "ship it", Status: db.GoalChecking, ReviewerModel: "Cheap Model"}
	if got, want := goalStatusText(g), "Goal: ship it. Checking the work on Cheap Model."; got != want {
		t.Fatalf("goalStatusText = %q, want %q", got, want)
	}
}
