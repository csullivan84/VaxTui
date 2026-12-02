package client

import (
	"net/http"
	"strings"
	"testing"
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
			end, err := waitForEndOfTurn(cc, httpClient, baseURL, id)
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
