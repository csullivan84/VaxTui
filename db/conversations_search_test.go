package db

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"shelley.exe.dev/db/generated"
)

func TestSearchConversationsPreferSlugMatches(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()
	ctx := t.Context()

	fixtures := []struct {
		slug     *string
		archived bool
		message  bool
		updated  string
	}{
		{stringPtr("pelican-older"), false, false, "2024-01-01 00:00:00"},
		{stringPtr("project-pelican-notes"), false, true, "2024-01-02 00:00:00"},
		{stringPtr("archived-pelican"), true, false, "2024-01-03 00:00:00"},
		{stringPtr("active-notes"), false, true, "2024-01-04 00:00:00"},
		{nil, false, true, "2024-01-05 00:00:00"},
		{stringPtr("active-latest"), false, true, "2024-01-06 00:00:00"},
		{stringPtr("archived-notes"), true, true, "2024-01-07 00:00:00"},
		{stringPtr("unrelated"), false, false, "2024-01-08 00:00:00"},
	}
	ids := make([]string, len(fixtures))
	for i, fixture := range fixtures {
		conv, err := db.CreateConversation(ctx, fixture.slug, true, nil, nil, ConversationOptions{})
		if err != nil {
			t.Fatal(err)
		}
		ids[i] = conv.ConversationID
		if fixture.message {
			for range 2 {
				if _, err := db.CreateMessage(ctx, CreateMessageParams{
					ConversationID: conv.ConversationID,
					Type:           MessageTypeAgent,
					LLMData:        map[string]any{"Content": []any{map[string]any{"Type": 2, "Text": "A pelican by the bay"}}},
				}); err != nil {
					t.Fatal(err)
				}
			}
		}
		if fixture.archived {
			if _, err := db.ArchiveConversation(ctx, conv.ConversationID); err != nil {
				t.Fatal(err)
			}
		}
		if err := db.Pool().Exec(ctx, "UPDATE conversations SET updated_at = ? WHERE conversation_id = ?", fixture.updated, conv.ConversationID); err != nil {
			t.Fatal(err)
		}
	}

	for _, tc := range []struct {
		name   string
		search func(context.Context, string, int64, int64) ([]ConversationListItem, error)
		want   []string
	}{
		{
			name: "FTS",
			search: func(ctx context.Context, query string, limit, offset int64) ([]ConversationListItem, error) {
				hits, err := db.SearchConversationsFTS(ctx, query, limit, offset)
				items := make([]ConversationListItem, len(hits))
				for i, hit := range hits {
					items[i] = hit.ConversationListItem
				}
				return items, err
			},
			want: []string{ids[1], ids[0], ids[2], ids[5], ids[4], ids[3], ids[6]},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			check := func(limit, offset int64, want []string) {
				t.Helper()
				results, err := tc.search(ctx, "PELICAN", limit, offset)
				if err != nil {
					t.Fatal(err)
				}
				got := make([]string, len(results))
				for i, result := range results {
					got[i] = result.ConversationID
				}
				if !slices.Equal(got, want) {
					t.Fatalf("limit=%d offset=%d: got %v, want %v", limit, offset, got, want)
				}
			}
			check(50, 0, tc.want)
			for i, id := range tc.want {
				check(1, int64(i), []string{id})
			}
			check(1, int64(len(tc.want)), nil)
		})
	}
}

func TestSearchConversationsFTSShortQueries(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()
	ctx := t.Context()

	active, err := db.CreateConversation(ctx, stringPtr("pelican-猫咪-jq-r"), true, nil, nil, ConversationOptions{})
	if err != nil {
		t.Fatal(err)
	}
	archived, err := db.CreateConversation(ctx, stringPtr("pelican-猫咪-jq-r-archived"), true, nil, nil, ConversationOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ArchiveConversation(ctx, archived.ConversationID); err != nil {
		t.Fatal(err)
	}
	messageOnly, err := db.CreateConversation(ctx, stringPtr("notes"), true, nil, nil, ConversationOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateMessage(ctx, CreateMessageParams{
		ConversationID: messageOnly.ConversationID,
		Type:           MessageTypeAgent,
		LLMData:        map[string]any{"Content": []any{map[string]any{"Type": 2, "Text": "A pelican 猫咪 nearby; use jq and R"}}},
	}); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		query       string
		matchesBody bool
	}{
		{"p", false},
		{"pe", false},
		{"猫", false},
		{"猫咪", true},
		{"j", false},
		{"jq", true},
		{"JQ", true},
		{"r", true},
	} {
		t.Run(tc.query, func(t *testing.T) {
			results, err := db.SearchConversationsFTS(ctx, tc.query, 50, 0)
			if err != nil {
				t.Fatal(err)
			}
			got := make([]string, len(results))
			for i, result := range results {
				got[i] = result.ConversationID
				if result.ConversationID != messageOnly.ConversationID && result.Snippet != "" {
					t.Errorf("slug-only match returned a message snippet: %q", result.Snippet)
				}
			}
			want := []string{active.ConversationID, archived.ConversationID}
			if tc.matchesBody {
				want = append(want, messageOnly.ConversationID)
			}
			if !slices.Equal(got, want) {
				t.Fatalf("got %v, want %v", got, want)
			}
			if tc.matchesBody && !strings.Contains(results[2].Snippet, SnippetMarkStart) {
				t.Fatalf("message match missing highlighted snippet: %#v", results[2])
			}
			page, err := db.SearchConversationsFTS(ctx, tc.query, 1, int64(len(want)))
			if err != nil {
				t.Fatal(err)
			}
			if len(page) != 0 {
				t.Fatalf("result past the last page: %#v", page)
			}
		})
	}

	results, err := db.SearchConversationsFTS(ctx, "pel", 50, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 3 || results[2].ConversationID != messageOnly.ConversationID || results[2].Snippet == "" {
		t.Fatalf("three-character prefix did not search messages: %#v", results)
	}

	for _, tc := range []struct {
		query string
		match bool
	}{
		{"jq r", true},
		{"JQ peli", true},
		{"j peli", false},
		{"j q", false},
	} {
		t.Run(tc.query, func(t *testing.T) {
			results, err := db.SearchConversationsFTS(ctx, tc.query, 50, 0)
			if err != nil {
				t.Fatal(err)
			}
			if tc.match {
				if len(results) != 1 || results[0].ConversationID != messageOnly.ConversationID || results[0].Snippet == "" {
					t.Fatalf("expected message-only match: %#v", results)
				}
			} else if len(results) != 0 {
				t.Fatalf("short terms matched message prefixes: %#v", results)
			}
		})
	}
}

func TestSearchConversationsFTS(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	// Active conversation with a message mentioning "pelican"
	active, err := db.CreateConversation(ctx, stringPtr("active-bird"), true, nil, nil, ConversationOptions{})
	if err != nil {
		t.Fatalf("create active: %v", err)
	}
	if _, err := db.CreateMessage(ctx, CreateMessageParams{
		ConversationID: active.ConversationID,
		Type:           MessageTypeUser,
		UserData:       map[string]any{"Content": []any{map[string]any{"Type": 2, "Text": "I saw a pelican by the bay"}}},
	}); err != nil {
		t.Fatalf("create user msg: %v", err)
	}
	if _, err := db.CreateMessage(ctx, CreateMessageParams{
		ConversationID: active.ConversationID,
		Type:           MessageTypeAgent,
		LLMData:        map[string]any{"Content": []any{map[string]any{"Type": 2, "Text": "That pelican had a silver beak"}}},
	}); err != nil {
		t.Fatalf("create second matching msg: %v", err)
	}

	// Archived conversation with a message mentioning "pelican" too
	archived, err := db.CreateConversation(ctx, stringPtr("old-notes"), true, nil, nil, ConversationOptions{})
	if err != nil {
		t.Fatalf("create archived: %v", err)
	}
	if _, err := db.CreateMessage(ctx, CreateMessageParams{
		ConversationID: archived.ConversationID,
		Type:           MessageTypeAgent,
		LLMData:        map[string]any{"Content": []any{map[string]any{"Type": 2, "Text": "A pelican is a large waterbird"}}},
	}); err != nil {
		t.Fatalf("create agent msg: %v", err)
	}
	if _, err := db.ArchiveConversation(ctx, archived.ConversationID); err != nil {
		t.Fatalf("archive: %v", err)
	}

	// Decoy conversation with no matching content.
	if _, err := db.CreateConversation(ctx, stringPtr("decoy"), true, nil, nil, ConversationOptions{}); err != nil {
		t.Fatalf("create decoy: %v", err)
	}

	results, err := db.SearchConversationsFTS(ctx, "pelican", 50, 0)
	if err != nil {
		t.Fatalf("SearchConversationsFTS: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("expected 2 results, got %d: %#v", len(results), results)
	}
	gotActive := false
	gotArchived := false
	for _, r := range results {
		if r.Conversation.ConversationID == active.ConversationID {
			gotActive = true
		}
		if r.Conversation.ConversationID == archived.ConversationID {
			gotArchived = true
		}
		// Every FTS hit should come with a snippet that contains both
		// the matched term and our mark sentinels.
		if r.Snippet == "" {
			t.Errorf("missing snippet for %s", r.Conversation.ConversationID)
		}
		if !strings.Contains(r.Snippet, SnippetMarkStart) || !strings.Contains(r.Snippet, SnippetMarkEnd) {
			t.Errorf("snippet missing mark sentinels: %q", r.Snippet)
		}
		if !strings.Contains(strings.ToLower(r.Snippet), "pelican") {
			t.Errorf("snippet does not contain match term: %q", r.Snippet)
		}
	}
	if !gotActive || !gotArchived {
		t.Errorf("missing expected conversations: active=%v archived=%v", gotActive, gotArchived)
	}
	var snippets []generated.SearchConversationsFTSSnippetsRow
	if err := db.pool.Rx(ctx, func(ctx context.Context, rx *Rx) error {
		match := `"pelican"*`
		var err error
		snippets, err = generated.New(rx.Conn()).SearchConversationsFTSSnippets(ctx, generated.SearchConversationsFTSSnippetsParams{
			MarkStart: SnippetMarkStart,
			MarkEnd:   SnippetMarkEnd,
			FtsMatch:  &match,
			ConvIds:   []string{active.ConversationID, archived.ConversationID},
		})
		return err
	}); err != nil {
		t.Fatalf("SearchConversationsFTSSnippets: %v", err)
	}
	if len(snippets) != 2 {
		t.Fatalf("SearchConversationsFTSSnippets returned %d rows, want one per conversation", len(snippets))
	}

	// Slug match should still work even with no message hits.
	results, err = db.SearchConversationsFTS(ctx, "decoy", 50, 0)
	if err != nil {
		t.Fatalf("SearchConversationsFTS slug: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("expected 1 slug result, got %d", len(results))
	}
	// Slug-only hits have no snippet.
	if results[0].Snippet != "" {
		t.Errorf("expected empty snippet for slug-only match, got %q", results[0].Snippet)
	}

	// Prefix matching: typing "peli" should still find the pelican messages.
	results, err = db.SearchConversationsFTS(ctx, "peli", 50, 0)
	if err != nil {
		t.Fatalf("SearchConversationsFTS prefix: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("expected 2 prefix results, got %d", len(results))
	}

	// Empty query returns no results without erroring.
	emptyResults, err := db.SearchConversationsFTS(ctx, "   ", 50, 0)
	if err != nil {
		t.Fatalf("empty query: %v", err)
	}
	if len(emptyResults) != 0 {
		t.Errorf("expected 0 results for empty query, got %d", len(emptyResults))
	}

	// FTS5 syntax characters in user input must not break the query.
	if _, err := db.SearchConversationsFTS(ctx, `pel"ican AND foo*`, 50, 0); err != nil {
		t.Fatalf("escaped query: %v", err)
	}

	// A literal % in the search query must not match every slug via LIKE.
	noise, err := db.SearchConversationsFTS(ctx, "%", 50, 0)
	if err != nil {
		t.Fatalf("percent query: %v", err)
	}
	if len(noise) != 0 {
		t.Errorf("expected 0 results for bare %% query, got %d", len(noise))
	}
}

// TestSearchConversationsFTSStripsCitationMarkers checks the search snippet,
// which is built from raw message JSON and is client-facing.
func TestSearchConversationsFTSStripsCitationMarkers(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	conv, err := db.CreateConversation(ctx, stringPtr("cited"), true, nil, nil, ConversationOptions{})
	if err != nil {
		t.Fatalf("create conversation: %v", err)
	}
	text := "A pelican is a large waterbird\ue200cite\ue202turn1search0\ue201 that fishes in flocks."
	if _, err := db.CreateMessage(ctx, CreateMessageParams{
		ConversationID: conv.ConversationID,
		Type:           MessageTypeAgent,
		LLMData:        map[string]any{"Content": []any{map[string]any{"Type": 2, "Text": text}}},
	}); err != nil {
		t.Fatalf("create agent msg: %v", err)
	}

	results, err := db.SearchConversationsFTS(ctx, "pelican", 50, 0)
	if err != nil {
		t.Fatalf("SearchConversationsFTS: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("expected 1 result, got %d", len(results))
	}
	snippet := results[0].Snippet
	if strings.ContainsAny(snippet, "\ue200\ue201\ue202\ue203") {
		t.Errorf("snippet contains citation markers: %q", snippet)
	}
	if strings.Contains(snippet, "citeturn1search0") {
		t.Errorf("snippet contains citation payload: %q", snippet)
	}
	if !strings.Contains(snippet, "that fishes in flocks.") {
		t.Errorf("snippet lost text following the citation: %q", snippet)
	}
}

func TestSearchConversationsFTSBodyPaginationUsesUpdatedOrder(t *testing.T) {
	database := setupTestDB(t)
	defer database.Close()
	var ids []string
	for _, name := range []string{"first", "second"} {
		slug := name
		c, err := database.CreateConversation(t.Context(), &slug, true, nil, nil, ConversationOptions{})
		if err != nil {
			t.Fatal(err)
		}
		_, err = database.CreateMessage(t.Context(), CreateMessageParams{ConversationID: c.ConversationID, Type: MessageTypeUser, LLMData: map[string]any{"Content": []any{map[string]any{"Type": 2, "Text": "needle"}}}})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, c.ConversationID)
	}
	if err := database.Pool().Exec(t.Context(), "UPDATE conversations SET updated_at='2099-01-01T00:00:00Z' WHERE conversation_id=?", ids[0]); err != nil {
		t.Fatal(err)
	}
	for offset, want := range ids {
		hits, err := database.SearchConversationsFTS(t.Context(), "needle", 1, int64(offset))
		if err != nil {
			t.Fatal(err)
		}
		if len(hits) != 1 || hits[0].ConversationID != want {
			t.Fatalf("page %d: %#v, want %s", offset, hits, want)
		}
	}
}

// Ask Shelley's own search chats stay out of search, and each hit names the
// message its snippet came from so Ask Shelley can quote around it.
func TestSearchConversationsFTSSkipsSearchChatsAndNamesSnippetMessage(t *testing.T) {
	database := setupTestDB(t)
	defer database.Close()
	ctx := t.Context()
	normal, err := database.CreateConversation(ctx, stringPtr("normal-chat"), true, nil, nil, ConversationOptions{})
	if err != nil {
		t.Fatal(err)
	}
	search, err := database.CreateConversation(ctx, stringPtr("ask-shelley-0000"), true, nil, nil, ConversationOptions{Kind: "search"})
	if err != nil {
		t.Fatal(err)
	}
	var hit *generated.Message
	for _, c := range []*generated.Conversation{normal, search} {
		m, err := database.CreateMessage(ctx, CreateMessageParams{ConversationID: c.ConversationID, Type: MessageTypeUser, LLMData: map[string]any{"Content": []any{map[string]any{"Type": 2, "Text": "find the walrus"}}}})
		if err != nil {
			t.Fatal(err)
		}
		if c == normal {
			hit = m
		}
	}
	for _, query := range []string{"walrus", "ask-shelley"} {
		results, err := database.SearchConversationsFTS(ctx, query, 50, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range results {
			if r.ConversationID == search.ConversationID {
				t.Fatalf("%q found the search chat: %#v", query, results)
			}
		}
		if query == "walrus" && (len(results) != 1 || results[0].SnippetMessageID != hit.MessageID) {
			t.Fatalf("walrus: want the normal chat with snippet message %s, got %#v", hit.MessageID, results)
		}
	}
}

// messages_fts indexes what each message says wherever it is stored: rows
// from before migration 095 are reindexed, and the triggers index new rows.
func TestMessagesFTSIndexesWhatMessagesSay(t *testing.T) {
	database := setupDBMigratedThrough(t, 94)
	defer database.Close()
	ctx := t.Context()

	text := func(s string) map[string]any { return map[string]any{"Type": 2, "Text": s} }
	content := func(c ...map[string]any) map[string]any { return map[string]any{"Content": c} }
	insert := func(conv string, seq int, kind MessageType, llmData, userData any) {
		t.Helper()
		var ud any
		if userData != nil {
			b, err := json.Marshal(userData)
			if err != nil {
				t.Fatal(err)
			}
			ud = string(b)
		}
		ld, err := json.Marshal(llmData)
		if err != nil {
			t.Fatal(err)
		}
		if err := database.pool.Exec(ctx, `INSERT INTO messages(message_id, conversation_id, sequence_id, type, llm_data, user_data) VALUES(?, ?, ?, ?, ?, ?)`,
			uuid.New().String(), conv, seq, string(kind), string(ld), ud); err != nil {
			t.Fatal(err)
		}
	}

	// Before migration 095: a command in a tool input, and a compaction
	// summary whose user_data has no Text.
	oldSchemaConversation(t, database, "before", ConversationOptions{})
	insert("before", 1, MessageTypeAgent, content(map[string]any{"Type": 5, "ToolName": "bash", "ToolInput": map[string]any{"command": "grep -rn zebrafish ./src"}}), nil)
	insert("before", 2, MessageTypeUser, content(text("ocelot checkpoint")), map[string]any{"distilled": "true"})
	if err := database.Migrate(ctx); err != nil {
		t.Fatal(err)
	}

	// After it: an in-place compaction note, an original with a carried copy,
	// and a tool result holding image data.
	oldSchemaConversation(t, database, "after", ConversationOptions{})
	insert("after", 1, MessageTypeInPlaceCompaction, nil, map[string]any{"squishes": []any{map[string]any{"from_sequence_id": 1, "to_sequence_id": 2, "summary": "narwhal plan decided"}}})
	insert("after", 2, MessageTypeUser, content(text("quokka question")), nil)
	insert("after", 3, MessageTypeUser, content(text("quokka question")), map[string]any{"compaction_carried": "true"})
	insert("after", 4, MessageTypeUser, content(map[string]any{"Type": 6, "ToolResult": []any{map[string]any{"Type": 7, "Data": "UVVKREVGR0hJSktM"}}}), nil)
	// Tool output is indexed whole; only tool inputs are capped.
	insert("after", 5, MessageTypeUser, content(map[string]any{"Type": 6, "ToolResult": []any{text(strings.Repeat("log line ", 600) + "pangolin")}}), nil)
	insert("after", 6, MessageTypeAgent, content(map[string]any{"Type": 5, "ToolName": "patch", "ToolInput": map[string]any{"content": strings.Repeat("x ", 2100) + "tapir"}}), nil)

	for term, conv := range map[string]string{"zebrafish": "before", "ocelot": "before", "narwhal": "after"} {
		results, err := database.SearchConversationsFTS(ctx, term, 10, 0)
		if err != nil {
			t.Fatal(err)
		}
		if len(results) != 1 || results[0].ConversationID != conv {
			t.Errorf("%s: want conversation %q, got %#v", term, conv, results)
		}
	}
	for match, want := range map[string]int{`"quokka"`: 1, `"UVVKREVGR0hJSktM"`: 0, `"pangolin"`: 1, `"tapir"`: 0} {
		var n int
		if err := database.pool.Rx(ctx, func(ctx context.Context, rx *Rx) error {
			return rx.Conn().QueryRowContext(ctx, "SELECT count(*) FROM messages_fts WHERE messages_fts MATCH ?", match).Scan(&n)
		}); err != nil {
			t.Fatal(err)
		}
		if n != want {
			t.Errorf("%s: %d indexed rows, want %d", match, n, want)
		}
	}
}

// SearchMessages finds messages in archived and subagent conversations, skips
// Ask Shelley chats, names each hit's place, and takes any input as terms.
func TestSearchMessages(t *testing.T) {
	database := setupTestDB(t)
	defer database.Close()
	ctx := t.Context()
	say := func(conv, s string) *generated.Message {
		t.Helper()
		m, err := database.CreateMessage(ctx, CreateMessageParams{ConversationID: conv, Type: MessageTypeAgent, LLMData: map[string]any{"Content": []any{map[string]any{"Type": 2, "Text": s}}}})
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	parent, err := database.CreateConversation(ctx, stringPtr("parent"), true, nil, nil, ConversationOptions{})
	if err != nil {
		t.Fatal(err)
	}
	child, err := database.CreateSubagentConversation(ctx, "child", parent.ConversationID, nil)
	if err != nil {
		t.Fatal(err)
	}
	ask, err := database.CreateConversation(ctx, stringPtr("ask"), true, nil, nil, ConversationOptions{Kind: "search"})
	if err != nil {
		t.Fatal(err)
	}
	say(parent.ConversationID, "unrelated")
	inChild := say(child.ConversationID, "the axolotl-tank failed")
	say(ask.ConversationID, "the axolotl-tank failed")
	if _, err := database.ArchiveConversation(ctx, parent.ConversationID); err != nil {
		t.Fatal(err)
	}

	hits, err := database.SearchMessages(ctx, `axolotl-tank "failed ./... &&`, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 {
		t.Fatalf("want one hit, got %#v", hits)
	}
	h := hits[0]
	if h.ConversationID != child.ConversationID || h.ParentConversationID == nil || *h.ParentConversationID != parent.ConversationID ||
		h.SequenceID != inChild.SequenceID || h.Generation != inChild.Generation || !strings.Contains(h.Snippet, "[axolotl-tank]") {
		t.Fatalf("hit %#v does not name message %d of %s", h, inChild.SequenceID, child.ConversationID)
	}
}
