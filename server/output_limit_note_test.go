package server

import (
	"encoding/json"
	"strings"
	"testing"

	"shelley.exe.dev/db"
	"shelley.exe.dev/llm"
)

// A reply cut off at the output limit leaves a row out of context and a note
// row marked output_limit_note, and the turn goes on to an answer.
func TestOutputLimitNoteContinuesTheTurn(t *testing.T) {
	t.Parallel()
	server, database, _ := newTestServer(t)
	conversation, err := database.CreateConversation(t.Context(), nil, true, nil, nil, db.ConversationOptions{})
	if err != nil {
		t.Fatal(err)
	}
	id := conversation.ConversationID
	postChatMessage(t, server, id, "maxTokens once")
	waitForIdle(t, server, id)

	rows, err := database.ListMessages(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	var last llm.Message
	for _, row := range rows {
		if row.LlmData == nil {
			continue
		}
		var m llm.Message
		if err := json.Unmarshal([]byte(*row.LlmData), &m); err != nil {
			t.Fatal(err)
		}
		switch {
		case m.ExcludedFromContext && row.Type == string(db.MessageTypeAgent):
			kinds = append(kinds, "cut")
		case row.UserData != nil && strings.Contains(*row.UserData, `"output_limit_note":true`):
			if !strings.HasPrefix(m.Content[0].Text, llm.OutputLimitNotePrefix) {
				t.Fatalf("note row says %q", m.Content[0].Text)
			}
			kinds = append(kinds, "note")
		case row.Type == string(db.MessageTypeAgent):
			kinds = append(kinds, "answer")
			last = m
		}
	}
	if got := strings.Join(kinds, " "); got != "cut note answer" {
		t.Fatalf("rows %q, want cut note answer", got)
	}
	if !last.EndOfTurn || last.ErrorType != llm.ErrorTypeNone || !strings.Contains(last.Content[0].Text, "Continued") {
		t.Fatalf("answer = %+v", last)
	}
}
