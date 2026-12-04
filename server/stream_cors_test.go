package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"shelley.exe.dev/db"
)

// Another site open in the same browser must not be able to read the
// conversation streams: they carry no CORS grant.
func TestStreamsGrantNoCrossOriginRead(t *testing.T) {
	t.Parallel()
	server, database, _ := newTestServer(t)
	conv, err := database.CreateConversation(t.Context(), nil, false, nil, nil, db.ConversationOptions{})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	server.RegisterRoutes(mux)

	for _, path := range []string{
		"/api/conversation/" + conv.ConversationID + "/stream",
		"/api/stream2?conversation=" + conv.ConversationID,
	} {
		t.Run(path, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			req := httptest.NewRequest("GET", path, nil).WithContext(ctx)
			req.Header.Set("Accept", "text/event-stream")
			req.Header.Set("Origin", "https://elsewhere.example")
			w := newResponseRecorderWithClose()
			done := make(chan struct{})
			go func() { defer close(done); mux.ServeHTTP(w, req) }()
			waitForSSEData(t, w, 5*time.Second)
			w.Close()
			cancel()
			<-done
			if got := w.Header().Get("Access-Control-Allow-Origin"); got != "" {
				t.Fatalf("Access-Control-Allow-Origin = %q, want none", got)
			}
		})
	}
}
