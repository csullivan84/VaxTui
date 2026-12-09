package client

import (
	"encoding/json"
	"reflect"
	"testing"

	"shelley.exe.dev/db"
	"shelley.exe.dev/llm"
)

// search finds a message by its tool output, and read -range returns that
// stretch with the tool call's input and the failed result's text.
func TestSearchAndReadRangeAgainstRealServer(t *testing.T) {
	ctx := t.Context()
	database, cc, httpClient, baseURL := newRealServer(t)
	conv, err := database.CreateConversation(ctx, nil, true, nil, nil, db.ConversationOptions{})
	if err != nil {
		t.Fatal(err)
	}
	add := func(kind db.MessageType, role llm.MessageRole, c llm.Content) int64 {
		t.Helper()
		m, err := database.CreateMessage(ctx, db.CreateMessageParams{ConversationID: conv.ConversationID, Type: kind, LLMData: llm.Message{Role: role, Content: []llm.Content{c}}})
		if err != nil {
			t.Fatal(err)
		}
		return m.SequenceID
	}
	add(db.MessageTypeUser, llm.MessageRoleUser, llm.Content{Type: llm.ContentTypeText, Text: "deploy the walrus service"})
	call := add(db.MessageTypeAgent, llm.MessageRoleAssistant, llm.Content{Type: llm.ContentTypeToolUse, ID: "t1", ToolName: "bash", ToolInput: json.RawMessage(`{"command":"make deploy-walrus"}`)})
	result := add(db.MessageTypeUser, llm.MessageRoleUser, llm.Content{Type: llm.ContentTypeToolResult, ToolUseID: "t1", ToolError: true, ToolResult: []llm.Content{{Type: llm.ContentTypeText, Text: "walrus: permission denied"}}})
	add(db.MessageTypeAgent, llm.MessageRoleAssistant, llm.Content{Type: llm.ContentTypeText, Text: "done"})

	raw, err := searchMessages(cc, httpClient, baseURL, "permission denied", 10)
	if err != nil {
		t.Fatal(err)
	}
	type hit struct {
		ConversationID string `json:"conversation_id"`
		SequenceID     int64  `json:"sequence_id"`
	}
	var hits []hit
	for _, r := range raw {
		var h hit
		if err := json.Unmarshal(r, &h); err != nil {
			t.Fatal(err)
		}
		hits = append(hits, h)
	}
	if len(hits) != 1 || hits[0].ConversationID != conv.ConversationID || hits[0].SequenceID != result {
		t.Fatalf("search hits = %+v, want message %d of %s", hits, result, conv.ConversationID)
	}

	sr, err := readRange(cc, httpClient, baseURL, conv.ConversationID, seqRange{call, result})
	if err != nil {
		t.Fatal(err)
	}
	var got []streamEvent
	for _, m := range sr.Messages {
		got = append(got, simplifyMessage(m))
	}
	want := []streamEvent{
		{SequenceID: call, Type: "agent", ToolCalls: []toolCall{{Name: "bash", Input: json.RawMessage(`{"command":"make deploy-walrus"}`)}}},
		{SequenceID: result, Type: "user", ToolResults: []toolResult{{Text: "walrus: permission denied", Error: true}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("read -range %d-%d =\n%+v\nwant\n%+v", call, result, got, want)
	}
}

func TestParseSeqRange(t *testing.T) {
	for in, want := range map[string]seqRange{"7": {7, 7}, "12-40": {12, 40}} {
		if got, err := parseSeqRange(in); err != nil || got != want {
			t.Errorf("parseSeqRange(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, in := range []string{"", "0", "5-3", "a-b", "4-"} {
		if _, err := parseSeqRange(in); err == nil {
			t.Errorf("parseSeqRange(%q) accepted", in)
		}
	}
}
