package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"shelley.exe.dev/db"
	"shelley.exe.dev/server/notifications"
)

// outcome is how a turn-end notification says the turn ended, for sounds.
func outcome(t *testing.T, event notifications.Event) string {
	t.Helper()
	raw, err := json.Marshal(event.Payload)
	if err != nil {
		t.Fatal(err)
	}
	var payload notifications.AgentDonePayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatal(err)
	}
	return payload.Outcome
}

// A turn end says whether the turn finished, failed, or left a goal paused
// for the user; a goal paused by Stop, or merely left paused, is not waiting.
func TestTurnEndOutcome(t *testing.T) {
	t.Parallel()
	server, database, _ := newTestServer(t)
	turnEnds := recordTurnEnds(t, server)
	nth := func(n int) string {
		t.Helper()
		waitFor(t, 20e9, func() bool { return turnEnds.count() >= n })
		return outcome(t, turnEnds.events[n-1])
	}

	done := newGoalConversation(t, database)
	postChatMessage(t, server, done, "echo: hi")
	if got := nth(1); got != "done" {
		t.Errorf("plain reply: outcome %q, want done", got)
	}

	failed := newGoalConversation(t, database)
	postChatMessage(t, server, failed, "fail the model broke")
	if got := nth(2); got != "error" {
		t.Errorf("failed request: outcome %q, want error", got)
	}

	blocked := newGoalConversation(t, database)
	postChatMessage(t, server, blocked, "/goal echo: BLOCKED: need an API key")
	waitForGoal(t, database, blocked, func(g *db.Goal) bool { return g.Status == db.GoalPaused })
	if got := nth(3); got != "waiting" {
		t.Errorf("blocked goal: outcome %q, want waiting", got)
	}
	// The goal stays paused; the next ordinary reply is just done.
	waitForGoalSettled(t, server, blocked)
	waitForIdle(t, server, blocked)
	postChatMessage(t, server, blocked, "echo: still there")
	if got := nth(4); got != "done" {
		t.Errorf("reply under a paused goal: outcome %q, want done", got)
	}
}

// A goal paused because its reviewer failed waits for /goal resume, so its
// turn end is waiting on the user.
func TestTurnEndOutcomeReviewerFailed(t *testing.T) {
	t.Parallel()
	server, database, _ := newTestServer(t)
	turnEnds := recordTurnEnds(t, server)
	id := newGoalConversation(t, database)
	postChatMessage(t, server, id, "/goal goal_done: fail my review")
	waitForGoal(t, database, id, func(g *db.Goal) bool {
		return g.Status == db.GoalPaused && strings.HasPrefix(g.Reason, "the reviewer failed")
	})
	waitFor(t, 20e9, func() bool { return turnEnds.count() >= 1 })
	for _, event := range turnEnds.events {
		if event.ConversationID != id {
			continue
		}
		if got := outcome(t, event); got != "waiting" {
			t.Errorf("reviewer failed: outcome %q, want waiting", got)
		}
	}
}

// A goal the user stops is not waiting on them: its turn end is just done.
func TestTurnEndOutcomeAfterStop(t *testing.T) {
	t.Parallel()
	server, database, _ := newTestServer(t)
	turnEnds := recordTurnEnds(t, server)
	id := newGoalConversation(t, database)
	postChatMessage(t, server, id, "/goal goal_done: reject me")
	waitFor(t, 20e9, func() bool {
		kinds, _ := goalNotices(t, database, id)
		return slices.Contains(kinds, goalNoticeRejected)
	})
	stopConversation(t, server, id)
	waitForGoal(t, database, id, func(g *db.Goal) bool { return g.Status == db.GoalPaused })
	waitFor(t, 20e9, func() bool { return turnEnds.count() >= 1 })
	for _, event := range turnEnds.events {
		if event.ConversationID != id {
			continue
		}
		if got := outcome(t, event); got != "done" {
			t.Errorf("stopped goal: outcome %q, want done", got)
		}
	}
}

// The end-of-turn hook hears the same outcome as the notifications, so a
// local hook can tell a finished turn from one waiting on the user.
func TestEndOfTurnHookInputCarriesOutcome(t *testing.T) {
	t.Parallel()
	s, database, _ := newTestServer(t)
	s.hooksDir = t.TempDir()
	dumps := t.TempDir()
	script := "#!/bin/sh\ncat > " + dumps + "/$$.tmp\nmv " + dumps + "/$$.tmp " + dumps + "/$$.json\n"
	if err := os.WriteFile(filepath.Join(s.hooksDir, hookEndOfTurn), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		waiting bool
		want    string
	}{{false, "done"}, {true, "waiting"}} {
		conv, err := database.CreateConversation(t.Context(), nil, true, nil, nil, db.ConversationOptions{})
		if err != nil {
			t.Fatal(err)
		}
		s.sendTurnEnd(t.Context(), conv, "predictable", tc.waiting)
		var input EndOfTurnHookInput
		waitFor(t, 20e9, func() bool {
			files, _ := filepath.Glob(filepath.Join(dumps, "*.json"))
			for _, f := range files {
				data, err := os.ReadFile(f)
				if err == nil && json.Unmarshal(data, &input) == nil && input.ConversationID == conv.ConversationID {
					return true
				}
			}
			return false
		})
		if input.Outcome != tc.want {
			t.Errorf("waiting=%v: hook input outcome %q, want %q", tc.waiting, input.Outcome, tc.want)
		}
	}
}
