package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"shelley.exe.dev/db"
)

// The agent's bash tool runs this build's `shelley`, as the secret marker
// tells it to, even on a host that has none on PATH.
// Not parallel: it points shelleyBinDir at a stub's directory.
func TestAgentBashFindsShelley(t *testing.T) {
	binDir := t.TempDir()
	stub := filepath.Join(binDir, "shelley")
	if err := os.WriteFile(stub, []byte("#!/bin/sh\necho stub \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	real := shelleyBinDir
	shelleyBinDir = func() string { return binDir }
	t.Cleanup(func() { shelleyBinDir = real })
	s, database, ps := newTestServer(t)
	dir := t.TempDir()
	conv, err := database.CreateConversation(t.Context(), nil, true, &dir, nil, db.ConversationOptions{})
	if err != nil {
		t.Fatal(err)
	}
	postChatMessage(t, s, conv.ConversationID, "bash: command -v shelley && shelley secret x")
	waitForIdle(t, s, conv.ConversationID)
	requests, err := json.Marshal(ps.GetRecentRequests())
	if err != nil {
		t.Fatal(err)
	}
	want, _ := json.Marshal(stub + "\nstub secret x\n")
	if !strings.Contains(string(requests), string(want)) {
		t.Fatalf("no %s in the model requests:\n%s", want, requests)
	}
}
