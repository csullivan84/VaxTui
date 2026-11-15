package server

import (
	"testing"

	"shelley.exe.dev/claudetool"
	"shelley.exe.dev/db"
	"shelley.exe.dev/db/generated"
	"shelley.exe.dev/server/notifications"
)

// turnEndRecorder records the end-of-turn notification events the server
// publishes. Channels are dispatched asynchronously, so tests observe the
// events instead.
type turnEndRecorder struct {
	t      *testing.T
	server *Server
	next   func() (StreamResponse, bool)
	events []notifications.Event
}

func recordTurnEnds(t *testing.T, server *Server) *turnEndRecorder {
	t.Helper()
	return &turnEndRecorder{t: t, server: server, next: server.streamPub.Subscribe(t.Context(), -1)}
}

func (r *turnEndRecorder) count() int {
	r.t.Helper()
	// Drain through a marker to include all events already published.
	marker := &ConversationState{}
	r.server.streamPub.Broadcast(StreamResponse{ConversationState: marker})
	for {
		response, ok := r.next()
		if !ok {
			r.t.Fatal("turn-end stream closed")
		}
		if response.ConversationState == marker {
			return len(r.events)
		}
		if response.NotificationEvent != nil {
			r.events = append(r.events, *response.NotificationEvent)
		}
	}
}

func TestPublishConversationStateHonorsDisableNotifications(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		opts    db.ConversationOptions
		wantHit bool
	}{
		{"default notifies", db.ConversationOptions{}, true},
		{"disabled suppresses", db.ConversationOptions{DisableNotifications: true}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			server, database, _ := newTestServer(t)
			ch := recordTurnEnds(t, server)

			conversation, err := database.CreateConversation(t.Context(), nil, true, nil, nil, tc.opts)
			if err != nil {
				t.Fatalf("failed to create conversation: %v", err)
			}

			// Simulate the agent finishing a turn.
			server.publishConversationState(ConversationState{
				ConversationID: conversation.ConversationID,
				Working:        false,
				Model:          "predictable",
			})

			got := ch.count() > 0
			if got != tc.wantHit {
				t.Fatalf("notification fired = %v, want %v (events=%d)", got, tc.wantHit, ch.count())
			}
		})
	}
}

func TestPublishConversationStateWaitsForDelegatedWork(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		setup   func(t *testing.T, s *Server, database *db.DB, conversationID string)
		wantHit bool
	}{
		{"idle subagent notifies", func(t *testing.T, s *Server, database *db.DB, id string) {
			if _, err := database.CreateSubagentConversation(t.Context(), "helper", id, nil); err != nil {
				t.Fatal(err)
			}
		}, true},
		{"working subagent suppresses", func(t *testing.T, s *Server, database *db.DB, id string) {
			child, err := database.CreateSubagentConversation(t.Context(), "helper", id, nil)
			if err != nil {
				t.Fatal(err)
			}
			if err := database.SetConversationAgentWorking(t.Context(), child.ConversationID, true); err != nil {
				t.Fatal(err)
			}
		}, false},
		{"running background job suppresses", func(t *testing.T, s *Server, database *db.DB, id string) {
			if err := s.recordBackgroundJob(t.Context(), claudetool.BackgroundJob{ID: "job1", ConversationID: id}); err != nil {
				t.Fatal(err)
			}
		}, false},
		{"exited background job notifies", func(t *testing.T, s *Server, database *db.DB, id string) {
			if err := s.recordBackgroundJob(t.Context(), claudetool.BackgroundJob{ID: "job1", ConversationID: id}); err != nil {
				t.Fatal(err)
			}
			if err := database.QueriesTx(t.Context(), func(q *generated.Queries) error {
				_, err := q.MarkBackgroundJobExited(t.Context(), "job1")
				return err
			}); err != nil {
				t.Fatal(err)
			}
		}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			server, database, _ := newTestServer(t)
			ch := recordTurnEnds(t, server)

			conversation, err := database.CreateConversation(t.Context(), nil, true, nil, nil, db.ConversationOptions{})
			if err != nil {
				t.Fatalf("failed to create conversation: %v", err)
			}
			tc.setup(t, server, database, conversation.ConversationID)

			server.publishConversationState(ConversationState{
				ConversationID: conversation.ConversationID,
				Working:        false,
				Model:          "predictable",
			})

			got := ch.count() > 0
			if got != tc.wantHit {
				t.Fatalf("notification fired = %v, want %v (events=%d)", got, tc.wantHit, ch.count())
			}
		})
	}
}
