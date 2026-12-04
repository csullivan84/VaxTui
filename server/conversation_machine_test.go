package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"shelley.exe.dev/db"
	"shelley.exe.dev/db/generated"
	"shelley.exe.dev/llm"
)

// fakeSSH stands in for ssh to the host "devbox", which is this machine
// (macOS's sshd can't run commands for a user who isn't root): it takes
// ssh's options, reports the control master running, and runs a command
// with a remote login shell's sh -c, so arguments go through the quoting a
// real one does. Any other host can't be reached.
const fakeSSH = `#!/bin/sh
op=
while [ $# -gt 0 ]; do
  case $1 in
    -o|-E) shift 2 ;;
    -O) op=$2; shift 2 ;;
    -N|-f|-T|-tt) op=${op:-$1}; shift ;;
    --) shift; break ;;
    *) break ;;
  esac
done
host=$1; shift
if [ "$host" != devbox ]; then
  echo "ssh: Could not resolve hostname $host: nodename nor servname provided, or not known" >&2
  exit 255
fi
case $op in -O*|check|exit|-N|-f) exit 0 ;; esac
SSH_CLIENT=fake exec sh -c "$*"
`

// useFakeSSH makes s reach "devbox" through fakeSSH.
func useFakeSSH(t *testing.T, s *Server) {
	t.Helper()
	program := filepath.Join(t.TempDir(), "ssh")
	if err := os.WriteFile(program, []byte(fakeSSH), 0o755); err != nil {
		t.Fatal(err)
	}
	s.sshHosts.program = program
	t.Cleanup(func() { os.RemoveAll(s.sshHosts.dir) })
}

func moveConversation(t *testing.T, s *Server, id, host, dir string) *httptest.ResponseRecorder {
	t.Helper()
	body, _ := json.Marshal(moveConversationRequest{Host: host, Dir: dir})
	req := httptest.NewRequest(http.MethodPut, "/api/conversation/"+id+"/machine", strings.NewReader(string(body)))
	req.SetPathValue("id", id)
	w := httptest.NewRecorder()
	s.handleMoveConversation(w, req)
	return w
}

// lastToolResult is the text of the conversation's latest tool result.
func lastToolResult(t *testing.T, database *db.DB, id string) string {
	t.Helper()
	var messages []generated.Message
	if err := database.Queries(t.Context(), func(q *generated.Queries) error {
		var err error
		messages, err = q.ListMessages(t.Context(), id)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	text := ""
	for _, msg := range messages {
		if msg.LlmData == nil {
			continue
		}
		var m llm.Message
		if json.Unmarshal([]byte(*msg.LlmData), &m) != nil {
			continue
		}
		for _, c := range m.Content {
			if c.Type == llm.ContentTypeToolResult {
				text = ""
				for _, r := range c.ToolResult {
					text += r.Text
				}
			}
		}
	}
	return text
}

// A conversation moved to an SSH host runs its tools there over ssh from its
// next turn; its model is
// told where, and moving it back runs them here again.
func TestMoveConversationToSSHHost(t *testing.T) {
	t.Parallel()
	h := NewTestHarness(t)
	s := h.server
	useFakeSSH(t, s)
	here, there := t.TempDir(), t.TempDir() // sshd runs here, as this user
	h.NewConversation("echo: hello", here)
	h.WaitResponse()
	id := h.ConversationID()

	if w := moveConversation(t, s, id, "devbox", there); w.Code != http.StatusOK {
		t.Fatalf("move: %d %s", w.Code, w.Body)
	}
	items, err := h.db.ListConversations(t.Context(), 10, 0)
	if err != nil || len(items) != 1 || items[0].SSHHost != "devbox" || derefString(items[0].Cwd) != there {
		t.Fatalf("listed after the move: %v %+v", err, items)
	}

	h.Chat(`bash@devbox: printf '%s|%s' "${SSH_CLIENT:+ssh}" "$PWD"`)
	h.WaitResponse()
	if got := lastToolResult(t, h.db, id); got != "ssh|"+there {
		t.Fatalf("bash on devbox: %q", got)
	}
	request := h.llm.GetLastRequest()
	var system strings.Builder
	for _, c := range request.System {
		system.WriteString(c.Text)
	}
	if !strings.Contains(system.String(), `ssh_target "devbox": runs over ssh on devbox, in your working directory there, which starts as `+there) {
		t.Fatalf("system prompt has no ssh_host block:\n%s", system.String())
	}
	for _, tool := range request.Tools {
		if tool.Name == "bash" && !strings.Contains(string(tool.InputSchema), `"ssh_target"`) {
			t.Fatalf("bash schema without ssh_target: %s", tool.InputSchema)
		}
	}
	// The agent was told, in context.
	if !strings.Contains(fmt.Sprint(request.Messages), "moved this conversation's work to devbox, in "+there) {
		t.Fatalf("no move notice in context: %v", request.Messages)
	}

	// A fork works where its source does.
	latest, err := h.db.GetLatestActionableMessage(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	fork, err := h.db.ForkConversation(t.Context(), id, latest.SequenceID)
	if err != nil {
		t.Fatal(err)
	}
	if host, err := h.db.GetConversationSSHHost(t.Context(), fork.ConversationID); err != nil || host == nil || host.Host != "devbox" || host.HostDir != here {
		t.Fatalf("fork's machine: %+v %v", host, err)
	}

	// The directory picker's change is this host's: refused while there.
	req := httptest.NewRequest(http.MethodPost, "/api/conversation/"+id+"/cwd", strings.NewReader(`{"cwd":"`+here+`"}`))
	w := httptest.NewRecorder()
	s.handleSetConversationCwd(w, req, id)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "works on devbox") {
		t.Fatalf("cwd change on an SSH host: %d %s", w.Code, w.Body)
	}

	// Back here, by default in the directory it had here.
	if w := moveConversation(t, s, id, "", ""); w.Code != http.StatusOK {
		t.Fatalf("move back: %d %s", w.Code, w.Body)
	}
	h.Chat("bash: pwd")
	h.WaitResponse()
	if got := strings.TrimSpace(lastToolResult(t, h.db, id)); got != here {
		t.Fatalf("bash here after moving back: %q", got)
	}
	request = h.llm.GetLastRequest()
	for _, c := range request.System {
		if strings.Contains(c.Text, "<ssh_host>") {
			t.Fatal("the ssh_host block outlived the move back")
		}
	}
	if host, err := h.db.GetConversationSSHHost(t.Context(), id); err != nil || host != nil {
		t.Fatalf("SSH host after moving back: %+v %v", host, err)
	}
}

// A move names a host ssh can't misread, an absolute directory, and a
// directory that exists where it goes; a refused move changes nothing.
func TestMoveConversationRefusals(t *testing.T) {
	t.Parallel()
	h := NewTestHarness(t)
	s := h.server
	useFakeSSH(t, s)
	here, there := t.TempDir(), t.TempDir()
	h.NewConversation("echo: hello", here)
	h.WaitResponse()
	id := h.ConversationID()

	for _, c := range []struct{ host, dir, want string }{
		{"-oProxyCommand=touch /tmp/pwned", there, "is not an SSH host"},
		{"user@-oProxyCommand=x", there, "is not an SSH host"},
		{"two words", there, "is not an SSH host"},
		{"localhost", there, "is this host"},
		{"devbox", "relative/dir", "absolute path"},
		{"devbox", "", "directory on devbox is required"},
		{"devbox", filepath.Join(there, "missing"), "devbox has no directory"},
		{"nobox", there, "could not reach nobox"},
		{"", filepath.Join(here, "missing"), "this host has no directory"},
	} {
		w := moveConversation(t, s, id, c.host, c.dir)
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), c.want) {
			t.Errorf("move to %q %q: %d %s, want %q", c.host, c.dir, w.Code, w.Body, c.want)
		}
	}
	conversation, err := h.db.GetConversationByID(t.Context(), id)
	if err != nil || derefString(conversation.Cwd) != here {
		t.Fatalf("a refused move moved it: %v %+v", err, conversation)
	}
	if host, err := h.db.GetConversationSSHHost(t.Context(), id); err != nil || host != nil {
		t.Fatalf("a refused move set a host: %+v %v", host, err)
	}

	// A subagent works on its conversation's machine.
	sub, err := h.db.CreateSubagentConversation(t.Context(), "helper", id, &here)
	if err != nil {
		t.Fatal(err)
	}
	if w := moveConversation(t, s, sub.ConversationID, "devbox", there); w.Code != http.StatusConflict {
		t.Fatalf("moving a subagent: %d %s", w.Code, w.Body)
	}
	if w := moveConversation(t, s, id, "devbox", there); w.Code != http.StatusOK {
		t.Fatalf("move: %d %s", w.Code, w.Body)
	}
	if host, err := h.db.GetConversationSSHHost(t.Context(), sub.ConversationID); err != nil || host == nil || host.Host != "devbox" {
		t.Fatalf("subagent's machine: %+v %v", host, err)
	}
	moved, err := h.db.GetConversationByID(context.WithoutCancel(t.Context()), sub.ConversationID)
	if err != nil || derefString(moved.Cwd) != there {
		t.Fatalf("subagent's directory after the move: %v %+v", err, moved)
	}
}

// A goal's verify command runs where the conversation works: on its SSH host,
// in its directory there.
func TestGoalVerifyRunsOnTheSSHHost(t *testing.T) {
	t.Parallel()
	h := NewTestHarness(t)
	s := h.server
	useFakeSSH(t, s)
	here, there := t.TempDir(), t.TempDir()
	h.NewConversation("echo: hello", here)
	h.WaitResponse()
	id := h.ConversationID()
	if w := moveConversation(t, s, id, "devbox", there); w.Code != http.StatusOK {
		t.Fatalf("move: %d %s", w.Code, w.Body)
	}

	postChatMessage(t, s, id, "/goal goal_done: it works\nverify: test \"$SSH_CLIENT\" = fake && touch verified")
	g := waitForGoal(t, h.db, id, func(g *db.Goal) bool { return g.Status != db.GoalActive && g.Status != db.GoalChecking })
	if g.Status != db.GoalDone {
		_, texts := goalNotices(t, h.db, id)
		t.Fatalf("goal = %+v, want done; notices: %q", g, texts[:min(len(texts), 2)])
	}
	if _, err := os.Stat(filepath.Join(there, "verified")); err != nil {
		t.Fatalf("the verify command did not run on devbox in %s: %v", there, err)
	}
	waitForGoalSettled(t, s, id)
	waitForIdle(t, s, id)

	// A host that can't be reached pauses the goal rather than starting
	// turn after turn.
	unreachable := filepath.Join(t.TempDir(), "ssh")
	if err := os.WriteFile(unreachable, []byte("#!/bin/sh\necho 'ssh: connect to host devbox: Connection refused' >&2\nexit 255\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	s.sshHosts.program = unreachable
	postChatMessage(t, s, id, "/goal goal_done: again\nverify: true")
	g = waitForGoal(t, h.db, id, func(g *db.Goal) bool { return g.Generation == 2 && g.Status == db.GoalPaused })
	if g.Turns != 1 || !strings.Contains(g.Reason, "could not reach devbox") {
		t.Fatalf("goal with devbox unreachable = %+v, want paused after one turn", g)
	}
}
