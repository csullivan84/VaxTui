package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"shelley.exe.dev/db"
	"shelley.exe.dev/llm"
)

// /clear during a turn ends the turn in the old generation, and sends what
// was queued behind it in the new one.
func TestStartNewGenerationDuringTurn(t *testing.T) {
	server, database, held, conv := newBtwTest(t)
	requireBtwStatus(t, postBtwChat(t, server, conv.ConversationID, ChatRequest{Message: "long job", Model: "predictable"}), http.StatusAccepted)
	held.waitCall(t, "long job")
	requireBtwStatus(t, postBtwChat(t, server, conv.ConversationID, ChatRequest{Message: "queued", Model: "predictable", Queue: true}), http.StatusAccepted)
	if _, err := server.startNewGeneration(t.Context(), conv.ConversationID); err != nil {
		t.Fatal(err)
	}
	call := held.waitCall(t, "queued")
	if n := len(call.request.Messages); n != 1 {
		t.Errorf("queued message went out with %d messages of context, want just itself", n)
	}
	releaseAndWaitIdle(t, server, conv.ConversationID, call)
	requireTurnsEndOnce(t, database, conv.ConversationID, 2)
}

// A turn that starts after /clear checked that the agent is idle, here a
// queued message draining, makes /clear decline with a conflict rather than
// abandon the turn in the old generation.
func TestStartNewGenerationRefusesTurnStartedMeanwhile(t *testing.T) {
	server, database, held, conv := newBtwTest(t)
	manager, err := server.getOrCreateConversationManager(t.Context(), conv.ConversationID, "")
	if err != nil {
		t.Fatal(err)
	}
	// Hold the drain of a queued message where it starts its turn: holding
	// the lifecycle lock, with the agent not yet working.
	draining, release := make(chan struct{}), make(chan struct{})
	releaseDrain := sync.OnceFunc(func() { close(release) })
	defer releaseDrain()
	record := manager.recordDrainedQueued
	manager.recordDrainedQueued = func(ctx context.Context, qm db.QueuedMessage, messages []llm.Message) (int64, error) {
		close(draining)
		<-release
		return record(ctx, qm, messages)
	}
	requireBtwStatus(t, postBtwChat(t, server, conv.ConversationID, ChatRequest{Message: "drained", Model: "predictable", Queue: true}), http.StatusAccepted)
	<-draining

	w := httptest.NewRecorder()
	cleared := make(chan struct{})
	go func() {
		defer close(cleared)
		server.handleStartNewGeneration(w, httptest.NewRequest(http.MethodPost, "/", nil), conv.ConversationID)
	}()
	waitLockingIn(t, "(*ConversationManager).resetLoopAfter")
	releaseDrain()
	<-cleared
	if w.Code != http.StatusConflict {
		t.Errorf("/clear while the drained turn starts: %d %s, want 409", w.Code, strings.TrimSpace(w.Body.String()))
	}
	releaseAndWaitIdle(t, server, conv.ConversationID, held.waitCall(t, "drained"))
	requireTurnsEndOnce(t, database, conv.ConversationID, 1)
}

// A turn that ends on its own while /clear waits to stop it isn't ended a
// second time.
func TestStartNewGenerationAfterTurnEnds(t *testing.T) {
	server, database, held, conv := newBtwTest(t)
	requireBtwStatus(t, postBtwChat(t, server, conv.ConversationID, ChatRequest{Message: "job", Model: "predictable"}), http.StatusAccepted)
	call := held.waitCall(t, "job")
	server.mu.Lock()
	manager := server.activeConversations[conv.ConversationID]
	server.mu.Unlock()
	// Keep /clear from stopping the turn until the turn has ended.
	manager.loopLifecycleMu.Lock()
	unlock := sync.OnceFunc(manager.loopLifecycleMu.Unlock)
	defer unlock()
	defer call.Release()
	cleared := make(chan error, 1)
	go func() {
		_, err := server.startNewGeneration(context.Background(), conv.ConversationID)
		cleared <- err
	}()
	waitLockingIn(t, "(*ConversationManager).cancelConversation")
	releaseAndWaitIdle(t, server, conv.ConversationID, call)
	unlock()
	if err := <-cleared; err != nil {
		t.Fatal(err)
	}
	requireTurnsEndOnce(t, database, conv.ConversationID, 2)
}

// requireTurnsEndOnce checks that the conversation has the given number of
// generations, each starting with its system prompt, and that every turn
// ended exactly once.
func requireTurnsEndOnce(t *testing.T, database *db.DB, conversationID string, generations int64) {
	t.Helper()
	conv, err := database.GetConversationByID(t.Context(), conversationID)
	if err != nil {
		t.Fatal(err)
	}
	if conv.AgentWorking || conv.CurrentGeneration != generations {
		t.Errorf("working=%v generation=%d, want idle in generation %d", conv.AgentWorking, conv.CurrentGeneration, generations)
	}
	msgs := listMessages(t, database, conversationID)
	ends := -1 // ends of the current turn; -1 before the first
	for i, m := range msgs {
		if i == 0 || m.Generation != msgs[i-1].Generation {
			if m.Type != string(db.MessageTypeSystem) {
				t.Errorf("generation %d starts with a %s message", m.Generation, m.Type)
			}
		}
		switch {
		case m.Type == string(db.MessageTypeUser):
			if ends == 0 {
				t.Errorf("turn before message %d never ended", m.SequenceID)
			}
			ends = 0
		case isAgentEndOfTurn(&m):
			if ends++; ends > 1 {
				t.Errorf("message %d ends a turn that had already ended", m.SequenceID)
			}
		}
	}
	if ends == 0 {
		t.Errorf("last turn never ended")
	}
	if t.Failed() {
		for _, m := range msgs {
			t.Logf("gen=%d seq=%d type=%s end=%v", m.Generation, m.SequenceID, m.Type, isAgentEndOfTurn(&m))
		}
	}
}
