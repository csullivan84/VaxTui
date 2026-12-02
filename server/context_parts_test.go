package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"shelley.exe.dev/db"
)

// After a turn, the context parts split the last request's input tokens into
// the system prompt, the tool definitions and the conversation.
func TestContextPartsSplitTheLastRequest(t *testing.T) {
	t.Parallel()
	server, database, _ := newTestServer(t)
	conversation, err := database.CreateConversation(t.Context(), nil, true, nil, nil, db.ConversationOptions{})
	if err != nil {
		t.Fatal(err)
	}
	id := conversation.ConversationID
	get := func() contextPartsResponse {
		t.Helper()
		w := httptest.NewRecorder()
		server.handleContextParts(w, httptest.NewRequest(http.MethodGet, "/api/conversation/"+id+"/context-parts", nil), id)
		var resp contextPartsResponse
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("%v: %s", err, w.Body.String())
		}
		return resp
	}
	if resp := get(); resp.Total != 0 || len(resp.Parts) != 0 {
		t.Fatalf("before any request: %+v, want nothing", resp)
	}

	postChatMessage(t, server, id, "echo: hello")
	waitForIdle(t, server, id)
	resp := get()
	if resp.Total == 0 || len(resp.Parts) != 3 {
		t.Fatalf("after a turn: %+v, want three parts of a nonzero total", resp)
	}
	var sum uint64
	for _, p := range resp.Parts {
		sum += p.Tokens
	}
	if sum != resp.Total || resp.Parts[0].Tokens == 0 || !strings.Contains(resp.Parts[1].Label, "tools") {
		t.Fatalf("parts %+v do not add up to %d with a system prompt and tools", resp.Parts, resp.Total)
	}
}

// Estimated fixed parts larger than the counted total never make the
// conversation negative.
func TestSplitContextClamps(t *testing.T) {
	resp := splitContext(100, 80, 50, 2)
	if got := []uint64{resp.Parts[0].Tokens, resp.Parts[1].Tokens, resp.Parts[2].Tokens}; got[0] != 80 || got[1] != 20 || got[2] != 0 {
		t.Fatalf("parts = %v, want [80 20 0]", got)
	}
}
