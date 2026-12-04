package client

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"shelley.exe.dev/db"
	"shelley.exe.dev/llm"
)

// chat -wait reports how the turn ended: its status, error type, the reply
// that ended it and the conversation's cost.
func TestTurnResultReportsHowTheTurnEnded(t *testing.T) {
	_, cc, httpClient, baseURL := newRealServer(t)
	for _, tc := range []struct{ prompt, status, errorType, reply string }{
		{"echo: hello", "done", "", "hello"},
		{"error: boom", "error", "llm_request", "boom"},
		{"maxTokens", "error", "truncation", "truncated"},
	} {
		t.Run(tc.prompt, func(t *testing.T) {
			var resp map[string]any
			body := buildChatRequestBody(tc.prompt, "predictable", t.TempDir(), true, "")
			if err := cc.doJSON(httpClient, http.MethodPost, baseURL+"/api/conversations/new", body, &resp); err != nil {
				t.Fatal(err)
			}
			id, _ := resp["conversation_id"].(string)
			end, err := waitForEndOfTurn(cc, httpClient, baseURL, id, 0)
			if err != nil {
				t.Fatal(err)
			}
			result, err := turnResult(cc, httpClient, baseURL, id, end)
			if err != nil {
				t.Fatal(err)
			}
			if result.ConversationID != id || result.Status != tc.status || result.ErrorType != tc.errorType || !strings.Contains(result.Reply, tc.reply) {
				t.Fatalf("result = %+v, want status %q, error type %q, reply containing %q", result, tc.status, tc.errorType, tc.reply)
			}
			if tc.status == "done" && result.CostUSD <= 0 {
				t.Fatalf("cost = %v, want the predictable model's cost", result.CostUSD)
			}
		})
	}
}

// chat -c ID -wait waits for the turn its own message started, not the
// conversation's first finished turn.
func TestWaitOnContinuedConversationReportsItsOwnTurn(t *testing.T) {
	_, cc, httpClient, baseURL := newRealServer(t)
	var resp map[string]any
	body := buildChatRequestBody("echo: first", "predictable", t.TempDir(), true, "")
	if err := cc.doJSON(httpClient, http.MethodPost, baseURL+"/api/conversations/new", body, &resp); err != nil {
		t.Fatal(err)
	}
	id, _ := resp["conversation_id"].(string)
	if _, err := waitForEndOfTurn(cc, httpClient, baseURL, id, 0); err != nil {
		t.Fatal(err)
	}
	sentAfter, err := lastSequenceID(cc, httpClient, baseURL, id)
	if err != nil {
		t.Fatal(err)
	}
	body = buildChatRequestBody("echo: second", "predictable", "", true, id)
	if err := cc.doJSON(httpClient, http.MethodPost, baseURL+"/api/conversation/"+id+"/chat", body, &resp); err != nil {
		t.Fatal(err)
	}
	messageID, _ := resp["message_id"].(string)
	if resp["status"] != "accepted" || messageID == "" {
		t.Fatalf("chat answer = %v, want accepted with a message id", resp)
	}
	end, err := waitForTurnOf(cc, httpClient, baseURL, id, sentAfter, messageID)
	if err != nil {
		t.Fatal(err)
	}
	result, err := turnResult(cc, httpClient, baseURL, id, end)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result.Reply, "second") {
		t.Fatalf("waited turn reply = %q, want the second turn's", result.Reply)
	}
}

// A /goal command that starts no turn answers with the row it recorded.
func TestGoalCommandResultIsTheRecordedReply(t *testing.T) {
	_, cc, httpClient, baseURL := newRealServer(t)
	var resp map[string]any
	body := buildChatRequestBody("echo: first", "predictable", t.TempDir(), true, "")
	if err := cc.doJSON(httpClient, http.MethodPost, baseURL+"/api/conversations/new", body, &resp); err != nil {
		t.Fatal(err)
	}
	id, _ := resp["conversation_id"].(string)
	if _, err := waitForEndOfTurn(cc, httpClient, baseURL, id, 0); err != nil {
		t.Fatal(err)
	}
	sentAfter, err := lastSequenceID(cc, httpClient, baseURL, id)
	if err != nil {
		t.Fatal(err)
	}
	body = buildChatRequestBody("/goal", "predictable", "", true, id)
	if err := cc.doJSON(httpClient, http.MethodPost, baseURL+"/api/conversation/"+id+"/chat", body, &resp); err != nil {
		t.Fatal(err)
	}
	if resp["status"] != "goal-command" {
		t.Fatalf("status = %v, want goal-command", resp["status"])
	}
	result, err := goalCommandResult(cc, httpClient, baseURL, id, sentAfter)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "done" || !strings.Contains(strings.ToLower(result.Reply), "goal") {
		t.Fatalf("result = %+v, want the goal status reply", result)
	}
}

// chat -wait /check waits for the second reader's row and reports it.
func TestCheckCommandResultIsTheCheckRow(t *testing.T) {
	database, cc, httpClient, baseURL := newRealServer(t)
	if err := database.SetFeatureFlagOverride(t.Context(), "check-command", "true"); err != nil {
		t.Fatal(err)
	}
	var resp map[string]any
	body := buildChatRequestBody("echo: the total is 42", "predictable", t.TempDir(), true, "")
	if err := cc.doJSON(httpClient, http.MethodPost, baseURL+"/api/conversations/new", body, &resp); err != nil {
		t.Fatal(err)
	}
	id, _ := resp["conversation_id"].(string)
	if _, err := waitForEndOfTurn(cc, httpClient, baseURL, id, 0); err != nil {
		t.Fatal(err)
	}
	sentAfter, err := lastSequenceID(cc, httpClient, baseURL, id)
	if err != nil {
		t.Fatal(err)
	}
	body = buildChatRequestBody("/check", "predictable", "", true, id)
	if err := cc.doJSON(httpClient, http.MethodPost, baseURL+"/api/conversation/"+id+"/chat", body, &resp); err != nil {
		t.Fatal(err)
	}
	messageID, _ := resp["message_id"].(string)
	if resp["status"] != "check-command" || messageID == "" {
		t.Fatalf("chat answer = %v, want check-command with the row's id", resp)
	}
	result, err := checkCommandResult(cc, httpClient, baseURL, id, sentAfter, messageID)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "done" || !strings.HasPrefix(result.Reply, "Check: ") {
		t.Fatalf("result = %+v, want the check row", result)
	}
}

// The row chat -c -wait counts from is the conversation's last, a
// bookkeeping row after the newest reply included, and 0 before any row.
func TestLastSequenceIDIsTheLastRow(t *testing.T) {
	database, cc, httpClient, baseURL := newRealServer(t)
	conv, err := database.CreateConversation(t.Context(), nil, true, nil, nil, db.ConversationOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if last, err := lastSequenceID(cc, httpClient, baseURL, conv.ConversationID); err != nil || last != 0 {
		t.Fatalf("empty conversation: last = %d, %v; want 0", last, err)
	}

	var resp map[string]any
	body := buildChatRequestBody("echo: first", "predictable", t.TempDir(), true, "")
	if err := cc.doJSON(httpClient, http.MethodPost, baseURL+"/api/conversations/new", body, &resp); err != nil {
		t.Fatal(err)
	}
	id, _ := resp["conversation_id"].(string)
	if _, err := waitForEndOfTurn(cc, httpClient, baseURL, id, 0); err != nil {
		t.Fatal(err)
	}
	slug, err := database.CreateUsageMessage(t.Context(), id, []llm.PurposedUsage{{Purpose: "slug", Usage: llm.Usage{InputTokens: 1}}})
	if err != nil {
		t.Fatal(err)
	}
	last, err := lastSequenceID(cc, httpClient, baseURL, id)
	if err != nil {
		t.Fatal(err)
	}
	if last != slug.SequenceID {
		t.Fatalf("last = %d, want the trailing slug row's %d", last, slug.SequenceID)
	}
}

// chat -c ID -wait sent while a turn runs waits for the turn its own message
// starts, not the running turn, whose end comes first.
func TestWaitOnBusyConversationReportsItsOwnTurn(t *testing.T) {
	_, cc, httpClient, baseURL := newRealServer(t)
	var resp map[string]any
	body := buildChatRequestBody("echo: first", "predictable", t.TempDir(), true, "")
	if err := cc.doJSON(httpClient, http.MethodPost, baseURL+"/api/conversations/new", body, &resp); err != nil {
		t.Fatal(err)
	}
	id, _ := resp["conversation_id"].(string)
	if _, err := waitForEndOfTurn(cc, httpClient, baseURL, id, 0); err != nil {
		t.Fatal(err)
	}
	// A turn whose only model request is still in flight when the next
	// message arrives: no later round takes the message, so it runs after.
	body = buildChatRequestBody("delay: 2", "predictable", "", true, id)
	if err := cc.doJSON(httpClient, http.MethodPost, baseURL+"/api/conversation/"+id+"/chat", body, &resp); err != nil {
		t.Fatal(err)
	}
	// The conversation can still be busy just after the first turn ends, so
	// the delay message may be queued. Wait for its own row: its turn has
	// started, and the next message queues behind it instead of being
	// drained together with it into one turn.
	delayID, _ := resp["message_id"].(string)
	if delayID == "" {
		t.Fatalf("chat answer %v names no message", resp)
	}
	started := fmt.Sprintf("%s/api/conversation/%s/stream?last_sequence_id=0", baseURL, id)
	if err := streamConversationURL(cc, httpClient, started, func(sr streamResponseWire) bool {
		return slices.ContainsFunc(sr.Messages, func(m messageWire) bool { return m.MessageID == delayID })
	}); err != nil {
		t.Fatal(err)
	}
	sentAfter, err := lastSequenceID(cc, httpClient, baseURL, id)
	if err != nil {
		t.Fatal(err)
	}
	body = buildChatRequestBody("echo: second", "predictable", "", true, id)
	if err := cc.doJSON(httpClient, http.MethodPost, baseURL+"/api/conversation/"+id+"/chat", body, &resp); err != nil {
		t.Fatal(err)
	}
	messageID, _ := resp["message_id"].(string)
	if messageID == "" {
		t.Fatalf("chat answer %v names no message", resp)
	}
	end, err := waitForTurnOf(cc, httpClient, baseURL, id, sentAfter, messageID)
	if err != nil {
		t.Fatal(err)
	}
	result, err := turnResult(cc, httpClient, baseURL, id, end)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(result.Reply) != "second" {
		t.Fatalf("waited turn reply = %q, want the second turn's", result.Reply)
	}
	// The window was hit: the running turn ended after sentAfter and before
	// the row of the message sent during it.
	var rows streamResponseWire
	if err := cc.doJSON(httpClient, http.MethodGet, fmt.Sprintf("%s/api/conversation/%s?last_sequence_id=%d", baseURL, id, sentAfter), nil, &rows); err != nil {
		t.Fatal(err)
	}
	earlierEnd := false
	for _, m := range rows.Messages {
		if m.MessageID == messageID {
			break
		}
		earlierEnd = earlierEnd || endsTurn(m)
	}
	if !earlierEnd {
		t.Fatal("no turn ended between sentAfter and the queued message's row; the test missed the window")
	}
}

// A message removed from the queue before it was sent ends the wait with an
// error instead of waiting for a turn that never comes.
func TestWaitForRemovedQueuedMessageFails(t *testing.T) {
	_, cc, httpClient, baseURL := newRealServer(t)
	var resp map[string]any
	body := buildChatRequestBody("delay: 2", "predictable", t.TempDir(), true, "")
	if err := cc.doJSON(httpClient, http.MethodPost, baseURL+"/api/conversations/new", body, &resp); err != nil {
		t.Fatal(err)
	}
	id, _ := resp["conversation_id"].(string)
	sentAfter, err := lastSequenceID(cc, httpClient, baseURL, id)
	if err != nil {
		t.Fatal(err)
	}
	body = buildChatRequestBody("echo: second", "predictable", "", true, id)
	body["queue"] = true
	if err := cc.doJSON(httpClient, http.MethodPost, baseURL+"/api/conversation/"+id+"/chat", body, &resp); err != nil {
		t.Fatal(err)
	}
	messageID, _ := resp["message_id"].(string)
	if resp["status"] != "queued" || messageID == "" {
		t.Fatalf("chat answer = %v, want queued with a message id", resp)
	}
	if err := cc.doJSON(httpClient, http.MethodPost, baseURL+"/api/conversation/"+id+"/cancel-queued?queued_id="+messageID, nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := waitForTurnOf(cc, httpClient, baseURL, id, sentAfter, messageID); err == nil || !strings.Contains(err.Error(), "left the queue") {
		t.Fatalf("wait = %v, want an error that the message left the queue", err)
	}
}

// When the stream closes before the awaited turn ends (the server restarted,
// a proxy cut it), the wait fails instead of reporting an empty "done".
func TestWaitFailsWhenStreamEndsBeforeTheTurn(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, `data: {"messages":[{"message_id":"m1","sequence_id":5,"type":"user"},{"message_id":"a1","sequence_id":6,"type":"agent"}],"conversation":{"queued_messages":""}}`+"\n\n")
	}))
	t.Cleanup(ts.Close)
	cc := &clientConfig{serverURL: ts.URL}
	if _, err := waitForEndOfTurn(cc, ts.Client(), ts.URL, "c1", 4); !errors.Is(err, errStreamEndedEarly) {
		t.Errorf("waitForEndOfTurn = %v, want %v", err, errStreamEndedEarly)
	}
	if _, err := waitForTurnOf(cc, ts.Client(), ts.URL, "c1", 4, "m1"); !errors.Is(err, errStreamEndedEarly) {
		t.Errorf("waitForTurnOf = %v, want %v", err, errStreamEndedEarly)
	}
}
