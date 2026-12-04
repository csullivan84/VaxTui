package client

import (
	"net/http"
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
	end, err := waitForEndOfTurn(cc, httpClient, baseURL, id, sentAfter)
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
	slug, err := database.CreateSlugMessage(t.Context(), id, []llm.PurposedUsage{{Purpose: "slug", Usage: llm.Usage{InputTokens: 1}}})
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
