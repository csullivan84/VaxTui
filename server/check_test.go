package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"shelley.exe.dev/db"
	"shelley.exe.dev/db/generated"
	"shelley.exe.dev/llm"
)

func postCheck(t *testing.T, s *Server, id string) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(ChatRequest{Message: "/check", Model: "predictable"})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/conversation/"+id+"/chat", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.handleChatConversation(w, req, id)
	return w
}

func checkRows(t *testing.T, database *db.DB, id string) []generated.Message {
	t.Helper()
	messages, err := database.ListMessages(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	var rows []generated.Message
	for _, m := range messages {
		if m.Type == string(db.MessageTypeCheck) {
			rows = append(rows, m)
		}
	}
	return rows
}

// /check is refused while its flag is off, and costs nothing.
func TestCheckCommandOffByDefault(t *testing.T) {
	t.Parallel()
	server, database, _ := newTestServer(t)
	id := newGoalConversation(t, database)
	postChatMessage(t, server, id, "echo: the answer is 42")
	waitForIdle(t, server, id)

	w := postCheck(t, server, id)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "Turn on check-command in Feature flags") {
		t.Fatalf("/check with the flag off = %d %q, want it refused", w.Code, w.Body.String())
	}
	if rows := checkRows(t, database, id); len(rows) != 0 {
		t.Fatalf("check rows = %d, want none", len(rows))
	}
}

// /check sends the last answer and the tool output behind it to the model
// in one request with no tools, and records the reply as a check row that
// stays out of the context and carries the request's usage.
func TestCheckCommandReadsTheLastAnswer(t *testing.T) {
	t.Parallel()
	server, database, ps := newTestServer(t)
	if err := database.SetFeatureFlagOverride(t.Context(), FlagCheckCommand.Name, "true"); err != nil {
		t.Fatal(err)
	}
	id := newGoalConversation(t, database)
	postChatMessage(t, server, id, "bash: echo total 84.12")
	waitForIdle(t, server, id)

	w := postCheck(t, server, id)
	if w.Code != http.StatusAccepted {
		t.Fatalf("/check = %d %q", w.Code, w.Body.String())
	}
	var resp struct {
		Status    string `json:"status"`
		MessageID string `json:"message_id"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Status != "check-command" || resp.MessageID == "" {
		t.Fatalf("/check reply = %+v, want check-command and the row's id", resp)
	}
	var rows []generated.Message
	waitFor(t, 10*time.Second, func() bool {
		rows = checkRows(t, database, id)
		return len(rows) > 0
	})
	row := rows[0]
	if row.MessageID != resp.MessageID || !row.ExcludedFromContext || row.OtherUsageData == nil {
		t.Fatalf("check row = %+v, want the announced id, excluded from context, with usage", row)
	}
	var msg llm.Message
	if err := json.Unmarshal([]byte(*row.LlmData), &msg); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(msg.Content[0].Text, "Check: ") {
		t.Fatalf("check text = %q, want a Check: line first", msg.Content[0].Text)
	}

	var request *llm.Request
	for _, r := range ps.GetRecentRequests() {
		if strings.HasPrefix(r.Messages[0].Content[0].Text, llm.CheckPrefix) {
			request = r
		}
	}
	if request == nil {
		t.Fatal("no check request")
	}
	prompt := request.Messages[0].Content[0].Text
	if len(request.Tools) != 0 || len(request.Messages) != 1 || !strings.Contains(prompt, "total 84.12") {
		t.Fatalf("check request: %d tools, %d messages, prompt %q; want no tools and the tool output", len(request.Tools), len(request.Messages), prompt)
	}
}

// /check waits for the turn to end, as /goal does.
func TestCheckCommandRefusedMidTurn(t *testing.T) {
	t.Parallel()
	server, database, _ := newTestServer(t)
	if err := database.SetFeatureFlagOverride(t.Context(), FlagCheckCommand.Name, "true"); err != nil {
		t.Fatal(err)
	}
	id := newGoalConversation(t, database)
	postChatMessage(t, server, id, "bash: sleep 1000")
	manager, err := server.getOrCreateConversationManager(t.Context(), id, "")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, 10*time.Second, manager.IsAgentWorking)
	if w := postCheck(t, server, id); w.Code != http.StatusConflict {
		t.Fatalf("/check mid-turn = %d %q, want 409", w.Code, w.Body.String())
	}
	stopConversation(t, server, id)
}

// The prompt names the answer's figures found nowhere in the tool output,
// as written (no trailing comma).
func TestCheckPromptNamesUnquotedFigures(t *testing.T) {
	prompt := checkPrompt("Due Oct 30, $84.12, 3 items", "Amount Due $84.12")
	if !strings.Contains(prompt, "found nowhere in the tool output: 30, 3\n") {
		t.Fatalf("prompt = %q, want 30 and 3 named", prompt)
	}
}

// stalledService answers no request until release is closed or the
// request's context ends.
type stalledService struct {
	llm.Service
	release chan struct{}
}

func (s stalledService) Do(ctx context.Context, _ *llm.Request) (*llm.Response, error) {
	select {
	case <-s.release:
		return &llm.Response{Content: []llm.Content{{Type: llm.ContentTypeText, Text: "Check: fine."}}}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// A check whose request runs out of time still records its failure, so
// the user hears it and chat -wait stops waiting.
func TestCheckCommandRecordsATimeout(t *testing.T) {
	t.Parallel()
	server, database, _ := newTestServer(t)
	id := newGoalConversation(t, database)
	manager, err := server.getOrCreateConversationManager(t.Context(), id, "")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	server.runCheck(ctx, manager, stalledService{release: make(chan struct{})}, "check-timeout", "prompt")
	rows := checkRows(t, database, id)
	if len(rows) != 1 || rows[0].MessageID != "check-timeout" {
		t.Fatalf("check rows = %+v, want the failed check recorded", rows)
	}
	var msg llm.Message
	if err := json.Unmarshal([]byte(*rows[0].LlmData), &msg); err != nil {
		t.Fatal(err)
	}
	if text := msg.Content[0].Text; !strings.HasPrefix(text, "Check failed: ") || !strings.Contains(text, "deadline exceeded") {
		t.Fatalf("check text = %q, want the timeout", text)
	}
}

// A second /check while one runs is refused, so a double send costs one
// request; once the first is recorded, /check runs again.
func TestCheckCommandOneAtATime(t *testing.T) {
	t.Parallel()
	server, database, _ := newTestServer(t)
	if err := database.SetFeatureFlagOverride(t.Context(), FlagCheckCommand.Name, "true"); err != nil {
		t.Fatal(err)
	}
	id := newGoalConversation(t, database)
	postChatMessage(t, server, id, "echo: the answer is 42")
	waitForIdle(t, server, id)
	manager, err := server.getOrCreateConversationManager(t.Context(), id, "")
	if err != nil {
		t.Fatal(err)
	}
	service := stalledService{release: make(chan struct{})}
	check := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		if !server.handleCheckCommand(t.Context(), w, manager, service, "/check") {
			t.Fatal("/check not handled")
		}
		return w
	}
	if w := check(); w.Code != http.StatusAccepted {
		t.Fatalf("first /check = %d %q", w.Code, w.Body.String())
	}
	if w := check(); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "A check is already running") {
		t.Fatalf("second /check = %d %q, want it refused", w.Code, w.Body.String())
	}
	close(service.release)
	waitFor(t, 10*time.Second, func() bool { return len(checkRows(t, database, id)) == 1 })
	waitFor(t, 10*time.Second, func() bool {
		w := httptest.NewRecorder()
		server.handleCheckCommand(t.Context(), w, manager, service, "/check")
		return w.Code == http.StatusAccepted
	})
	waitFor(t, 10*time.Second, func() bool { return len(checkRows(t, database, id)) == 2 })
}
