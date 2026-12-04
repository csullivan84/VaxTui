package server

import (
	"bufio"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"shelley.exe.dev/llm"
)

// The legacy per-conversation stream reads its snapshot from the database,
// then subscribes to live rows. A row recorded between the two was in
// neither, so `shelley client chat -wait` could wait forever for a turn end
// it had missed. Every row must arrive exactly once, in order, wherever it
// lands relative to the snapshot and the subscription.
func TestLegacyStreamDeliversRowsRecordedAroundTheSubscription(t *testing.T) {
	t.Parallel()
	database, cleanup := setupTestDB(t)
	t.Cleanup(cleanup)
	convID := seedConversation(t, database, 2)
	mux, srv := newTestStreamServer(t, database)

	record := func(text string) {
		t.Helper()
		if _, err := srv.getOrCreateConversationManager(t.Context(), convID, ""); err != nil {
			t.Fatalf("manager: %v", err)
		}
		msg := llm.Message{Role: llm.MessageRoleUser, Content: []llm.Content{{Type: llm.ContentTypeText, Text: text}}}
		if err := srv.recordMessage(t.Context(), convID, msg, "", llm.Usage{}, nil); err != nil {
			t.Fatalf("record %s: %v", text, err)
		}
	}
	srv.streamStageHook = func(stage string) {
		switch stage {
		case "snapshot-read":
			record("between-read-and-subscribe")
		case "subscribed":
			record("after-subscribe")
		}
	}

	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	req, err := http.NewRequestWithContext(t.Context(), "GET", ts.URL+"/api/conversation/"+convID+"/stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Accept-Encoding", "identity")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	var texts []string
	var seqs []int64
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 1<<20), 1<<20)
	for scanner.Scan() {
		line := strings.TrimPrefix(scanner.Text(), "data: ")
		frames := decodeSSE(line)
		if len(frames) == 0 {
			continue
		}
		f := frames[0]
		for _, m := range f.Messages {
			seqs = append(seqs, m.SequenceID)
			if m.LlmData != nil {
				texts = append(texts, *m.LlmData)
			}
		}
		if f.SnapshotComplete {
			// Live from here on: a row recorded now marks the end.
			record("live-sentinel")
		}
		if len(texts) > 0 && strings.Contains(texts[len(texts)-1], "live-sentinel") {
			break
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("read stream: %v", err)
	}

	for _, want := range []string{"between-read-and-subscribe", "after-subscribe", "live-sentinel"} {
		n := 0
		for _, text := range texts {
			if strings.Contains(text, want) {
				n++
			}
		}
		if n != 1 {
			t.Errorf("row %q delivered %d times, want once; rows: %v", want, n, texts)
		}
	}
	for i := 1; i < len(seqs); i++ {
		if seqs[i] <= seqs[i-1] {
			t.Errorf("sequence ids out of order or repeated: %v", seqs)
			break
		}
	}
}
