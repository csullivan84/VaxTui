package server

import (
	"bytes"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/josharian/sockpath"
	"shelley.exe.dev/db"
	"shelley.exe.dev/dtach"
	"shelley.exe.dev/llm"
)

// exitRecordingSpawner serves the command in-process like InProcessSpawner and
// records its exit status where exe-scroll's wrapper does. Each served session
// closes its channel on served once its socket is gone.
func exitRecordingSpawner(served chan<- struct{}) SpawnerFunc {
	return func(socket, logFile, cwd, command string, cols, rows uint16, extraEnv []string) (int, error) {
		exitPath := strings.TrimSuffix(socket, ".sock") + ".exit"
		wrapped := "(" + command + "); s=$?; printf '%s\\n' \"$s\" > " + exitPath + "; exit \"$s\""
		ready := make(chan struct{})
		go func() {
			_ = dtach.Serve(dtach.ServerOptions{
				SocketPath: socket,
				Command:    "bash",
				Args:       []string{"-c", wrapped},
				Dir:        cwd,
				Cols:       cols,
				Rows:       rows,
				Env:        extraEnv,
				Ready:      ready,
			})
			close(served)
		}()
		<-ready
		return os.Getpid(), nil
	}
}

// fifoCommand blocks on a named pipe, so the test decides when the command
// ends without sleeping.
func fifoCommand(t *testing.T, then string) (command, fifo string) {
	t.Helper()
	fifo = filepath.Join(t.TempDir(), "go")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	return "read -r line < " + fifo + "; " + then, fifo
}

func openTestMember(t *testing.T, srv *Server, herdID, memberID string) herdMemberAPI {
	t.Helper()
	req := httptest.NewRequest("POST", "/api/herds/"+herdID+"/members/"+memberID+"/open", nil)
	req.SetPathValue("herd_id", herdID)
	req.SetPathValue("member_id", memberID)
	w := httptest.NewRecorder()
	srv.handleMemberOpen(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("open: %d %s", w.Code, w.Body.String())
	}
	var m herdMemberAPI
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	if m.TerminalID == nil {
		t.Fatal("open left no terminal")
	}
	return m
}

func getTestMember(t *testing.T, srv *Server, herdID string) herdMemberAPI {
	t.Helper()
	req := httptest.NewRequest("GET", "/api/herds/"+herdID, nil)
	req.SetPathValue("herd_id", herdID)
	w := httptest.NewRecorder()
	srv.handleGetHerd(w, req)
	var herd herdAPI
	if err := json.Unmarshal(w.Body.Bytes(), &herd); err != nil {
		t.Fatal(err)
	}
	if len(herd.Members) != 1 {
		t.Fatalf("want one member, got %+v", herd.Members)
	}
	return herd.Members[0]
}

// manualHerdWatch keeps the background loop from starting, so the test's
// own passes at chosen times are the only ones.
func manualHerdWatch(srv *Server) *herdWatcher {
	w := srv.herdWatch
	w.mu.Lock()
	w.running = true
	w.mu.Unlock()
	return w
}

func mustCheck(t *testing.T, w *herdWatcher, now time.Time) (bool, []HerdAttentionItem) {
	t.Helper()
	open, transitions, err := w.check(t.Context(), now)
	if err != nil {
		t.Fatal(err)
	}
	return open, transitions
}

func TestHerdWatcherMarksAnExitWithItsCode(t *testing.T) {
	srv, _, _ := newTestServer(t)
	served := make(chan struct{})
	srv.terminals.SetSpawner(exitRecordingSpawner(served))
	manualHerdWatch(srv)
	herdID := createTestHerd(t, srv, "watched")
	command, fifo := fifoCommand(t, "exit 3")
	m := addRecipeMember(t, srv, herdID, "tests", recipeAPI{Command: command, Cwd: t.TempDir(), Env: map[string]string{}})
	openTestMember(t, srv, herdID, m.ID)

	w := srv.herdWatch
	t0 := time.Now()
	if open, transitions := mustCheck(t, w, t0); !open || len(transitions) != 0 {
		t.Fatalf("first pass is a silent baseline: open=%v %+v", open, transitions)
	}
	if open, transitions := mustCheck(t, w, t0.Add(time.Second)); !open || len(transitions) != 0 {
		t.Fatalf("no change, no event: open=%v %+v", open, transitions)
	}

	if err := os.WriteFile(fifo, []byte("go\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	<-served

	open, transitions := mustCheck(t, w, t0.Add(2*time.Second))
	if open {
		t.Fatal("no member is open after the exit, so the watcher may stop")
	}
	if len(transitions) != 1 || transitions[0].Kind != "exited" || transitions[0].ExitCode == nil || *transitions[0].ExitCode != 3 {
		t.Fatalf("want one exit with code 3, got %+v", transitions)
	}
	if transitions[0].Label != "tests" || transitions[0].HerdName != "watched" {
		t.Fatalf("the event names the herd and member: %+v", transitions[0])
	}
	if _, again := mustCheck(t, w, t0.Add(3*time.Second)); len(again) != 0 {
		t.Fatalf("an exit is reported once: %+v", again)
	}

	got := getTestMember(t, srv, herdID)
	if got.AttentionMark != "exited" || got.ExitCode == nil || *got.ExitCode != 3 {
		t.Fatalf("member API carries the mark: %+v", got)
	}
	if status := w.snapshot(); len(status.Items) != 1 || status.Transition != nil {
		t.Fatalf("snapshot lists the mark without a transition: %+v", status)
	}

	req := httptest.NewRequest("POST", "/api/herds/"+herdID+"/members/"+m.ID+"/acknowledge", nil)
	req.SetPathValue("herd_id", herdID)
	req.SetPathValue("member_id", m.ID)
	rec := httptest.NewRecorder()
	srv.handleMemberAcknowledge(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("acknowledge: %d %s", rec.Code, rec.Body.String())
	}
	if got := getTestMember(t, srv, herdID); got.AttentionMark != "" {
		t.Fatalf("acknowledged mark is cleared: %+v", got)
	}
	if status := w.snapshot(); len(status.Items) != 0 {
		t.Fatalf("acknowledged mark leaves the set: %+v", status)
	}
}

func TestHerdWatcherMarksAnExitBeforeItsFirstPass(t *testing.T) {
	srv, _, _ := newTestServer(t)
	served := make(chan struct{})
	srv.terminals.SetSpawner(exitRecordingSpawner(served))
	manualHerdWatch(srv)
	herdID := createTestHerd(t, srv, "quick")
	m := addRecipeMember(t, srv, herdID, "lint", recipeAPI{Command: "exit 5", Cwd: t.TempDir(), Env: map[string]string{}})
	openTestMember(t, srv, herdID, m.ID)
	<-served

	_, transitions := mustCheck(t, srv.herdWatch, time.Now())
	if len(transitions) != 1 || transitions[0].Kind != "exited" || *transitions[0].ExitCode != 5 {
		t.Fatalf("a command that fails at once is an exit: %+v", transitions)
	}
}

func TestHerdWatcherClosingAMemberIsNotAnExit(t *testing.T) {
	srv, _, _ := newTestServer(t)
	served := make(chan struct{})
	srv.terminals.SetSpawner(exitRecordingSpawner(served))
	manualHerdWatch(srv)
	herdID := createTestHerd(t, srv, "closing")
	command, fifo := fifoCommand(t, "exit 0")
	m := addRecipeMember(t, srv, herdID, "server", recipeAPI{Command: command, Cwd: t.TempDir(), Env: map[string]string{}})
	opened := openTestMember(t, srv, herdID, m.ID)
	t.Cleanup(func() {
		_ = os.WriteFile(fifo, []byte("done\n"), 0o600)
		<-served
	})

	t0 := time.Now()
	mustCheck(t, srv.herdWatch, t0)
	if err := srv.terminals.KillMode(*opened.TerminalID, true); err != nil {
		t.Fatal(err)
	}
	if _, transitions := mustCheck(t, srv.herdWatch, t0.Add(time.Second)); len(transitions) != 0 {
		t.Fatalf("a terminal closed on request leaves no exit status and no mark: %+v", transitions)
	}
}

func TestHerdWatcherMarksAPromptThatWaits(t *testing.T) {
	srv, _, _ := newTestServer(t)
	served := make(chan struct{})
	srv.terminals.SetSpawner(exitRecordingSpawner(served))
	manualHerdWatch(srv)
	herdID := createTestHerd(t, srv, "prompting")
	command, fifo := fifoCommand(t, "exit 0")
	m := addRecipeMember(t, srv, herdID, "deploy", recipeAPI{Command: command, Cwd: t.TempDir(), Env: map[string]string{}})
	opened := openTestMember(t, srv, herdID, m.ID)
	t.Cleanup(func() {
		_ = os.WriteFile(fifo, []byte("done\n"), 0o600)
		<-served
	})
	// The in-process server keeps no log; write what exe-scroll would.
	logFile := srv.terminals.Get(*opened.TerminalID).LogFile
	if err := os.WriteFile(logFile, []byte("Building\nContinue? [y/N] "), 0o600); err != nil {
		t.Fatal(err)
	}

	w := srv.herdWatch
	w.quiet = 15 * time.Second
	t0 := time.Now()
	mustCheck(t, w, t0)
	if _, transitions := mustCheck(t, w, t0.Add(10*time.Second)); len(transitions) != 0 {
		t.Fatalf("not quiet long enough yet: %+v", transitions)
	}
	_, transitions := mustCheck(t, w, t0.Add(16*time.Second))
	if len(transitions) != 1 || transitions[0].Kind != "waiting" {
		t.Fatalf("want waiting, got %+v", transitions)
	}
	if _, again := mustCheck(t, w, t0.Add(20*time.Second)); len(again) != 0 {
		t.Fatalf("waiting is reported once: %+v", again)
	}

	// New output ends the wait and clears the mark silently.
	f, err := os.OpenFile(logFile, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("y\nDeploying 3/9\n")
	f.Close()
	if _, transitions := mustCheck(t, w, t0.Add(21*time.Second)); len(transitions) != 0 {
		t.Fatalf("resuming is not an event: %+v", transitions)
	}
	if status := w.snapshot(); len(status.Items) != 0 {
		t.Fatalf("mark cleared once output resumes: %+v", status)
	}
	// Quiet again, but the last line is progress, not a prompt.
	if _, transitions := mustCheck(t, w, t0.Add(40*time.Second)); len(transitions) != 0 {
		t.Fatalf("a quiet non-prompt line is not waiting: %+v", transitions)
	}
}

func TestLooksLikePrompt(t *testing.T) {
	for line, want := range map[string]bool{
		"Continue? [y/N]":           true,
		"Overwrite file.txt? (y/n)": true,
		"Password:":                 true,
		"Press Enter to continue":   true,
		"user@host:~/src$":          false, // an idle shell is not asking anything
		"> ":                        true,
		"Deploying 3/9":             false,
		"ok  	pkg	0.2s":             false,
		"":                          false,
	} {
		if got := looksLikePrompt(line); got != want {
			t.Errorf("looksLikePrompt(%q) = %v, want %v", line, got, want)
		}
	}
}

func TestHerdWatcherMarksALinkedConversationThatNeedsTheUser(t *testing.T) {
	srv, database, _ := newTestServer(t)
	w := manualHerdWatch(srv)
	herdID := createTestHerd(t, srv, "agents")
	conv, err := database.CreateConversation(t.Context(), nil, true, nil, nil, db.ConversationOptions{})
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]any{
		"label":           "reviewer",
		"recipe":          recipeAPI{Command: "bash", Cwd: t.TempDir(), Env: map[string]string{}},
		"conversation_id": conv.ConversationID,
	})
	req := httptest.NewRequest("POST", "/api/herds/"+herdID+"/members", bytes.NewReader(body))
	req.SetPathValue("herd_id", herdID)
	rec := httptest.NewRecorder()
	srv.handleAddMemberRoute(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("add member: %d %s", rec.Code, rec.Body.String())
	}

	t0 := time.Now()
	mustCheck(t, w, t0)
	next, _, _, _, snapshot := srv.subscribeStream(t.Context())
	if len(snapshot.Items) != 0 {
		t.Fatalf("nothing marked yet: %+v", snapshot)
	}
	if _, err := database.CreateMessage(t.Context(), db.CreateMessageParams{
		ConversationID: conv.ConversationID,
		Type:           db.MessageTypeAgent,
		LLMData: llm.Message{
			Role:      llm.MessageRoleAssistant,
			Content:   []llm.Content{{Type: llm.ContentTypeText, Text: "Which branch?"}},
			EndOfTurn: true,
		},
	}); err != nil {
		t.Fatal(err)
	}
	_, transitions := mustCheck(t, w, t0.Add(time.Second))
	if len(transitions) != 1 || transitions[0].Kind != "needs_user" || transitions[0].Label != "reviewer" ||
		transitions[0].ConversationID != conv.ConversationID {
		t.Fatalf("want needs_user naming its conversation, got %+v", transitions)
	}
	frame, ok := next()
	if !ok || frame.HerdAttention == nil || frame.HerdAttention.Transition == nil ||
		frame.HerdAttention.Transition.Kind != "needs_user" || len(frame.HerdAttention.Items) != 1 {
		t.Fatalf("the change is broadcast with its transition: %+v", frame.HerdAttention)
	}

	if _, err := database.CreateMessage(t.Context(), db.CreateMessageParams{
		ConversationID: conv.ConversationID,
		Type:           db.MessageTypeUser,
		LLMData: llm.Message{
			Role:    llm.MessageRoleUser,
			Content: []llm.Content{{Type: llm.ContentTypeText, Text: "main"}},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if _, transitions := mustCheck(t, w, t0.Add(2*time.Second)); len(transitions) != 0 {
		t.Fatalf("answering is not an event: %+v", transitions)
	}
	frame, ok = next()
	if !ok || frame.HerdAttention == nil || frame.HerdAttention.Transition != nil || len(frame.HerdAttention.Items) != 0 {
		t.Fatalf("the cleared set is broadcast without a transition: %+v", frame.HerdAttention)
	}
}

// addLinkedMember adds a member running bash whose conversation's last
// message is an agent turn that ended, so the conversation waits on the user.
// The member's command ends when the test writes to the returned fifo.
func addLinkedMember(t *testing.T, srv *Server, database *db.DB, herdID, label string) (herdMemberAPI, string) {
	t.Helper()
	conv, err := database.CreateConversation(t.Context(), nil, true, nil, nil, db.ConversationOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.CreateMessage(t.Context(), db.CreateMessageParams{
		ConversationID: conv.ConversationID,
		Type:           db.MessageTypeAgent,
		LLMData: llm.Message{
			Role:      llm.MessageRoleAssistant,
			Content:   []llm.Content{{Type: llm.ContentTypeText, Text: "Done."}},
			EndOfTurn: true,
		},
	}); err != nil {
		t.Fatal(err)
	}
	command, fifo := fifoCommand(t, "exit 0")
	body, _ := json.Marshal(map[string]any{
		"label":           label,
		"recipe":          recipeAPI{Command: command, Cwd: t.TempDir(), Env: map[string]string{}},
		"conversation_id": conv.ConversationID,
	})
	req := httptest.NewRequest("POST", "/api/herds/"+herdID+"/members", bytes.NewReader(body))
	req.SetPathValue("herd_id", herdID)
	rec := httptest.NewRecorder()
	srv.handleAddMemberRoute(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("add member: %d %s", rec.Code, rec.Body.String())
	}
	var m herdMemberAPI
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	return m, fifo
}

func TestHerdWatcherOpeningAMemberWhoseConversationWaitsIsSilent(t *testing.T) {
	for _, baseline := range []bool{true, false} {
		name := "not seen before"
		if baseline {
			name = "seen before"
		}
		t.Run(name, func(t *testing.T) {
			srv, database, _ := newTestServer(t)
			served := make(chan struct{})
			srv.terminals.SetSpawner(exitRecordingSpawner(served))
			w := manualHerdWatch(srv)
			herdID := createTestHerd(t, srv, "agents")
			m, fifo := addLinkedMember(t, srv, database, herdID, "reviewer")
			t0 := time.Now()
			if baseline {
				mustCheck(t, w, t0)
			}
			openTestMember(t, srv, herdID, m.ID)
			t.Cleanup(func() {
				_ = os.WriteFile(fifo, []byte("done\n"), 0o600)
				<-served
			})
			if _, transitions := mustCheck(t, w, t0.Add(time.Second)); len(transitions) != 0 {
				t.Fatalf("opening a member whose conversation already waits is not an event: %+v", transitions)
			}
		})
	}
}

func TestHerdWatcherKeepsAnOpenThatLandsDuringAPass(t *testing.T) {
	srv, _, _ := newTestServer(t)
	served := make(chan struct{})
	srv.terminals.SetSpawner(exitRecordingSpawner(served))
	w := manualHerdWatch(srv)
	herdID := createTestHerd(t, srv, "quick")
	m := addRecipeMember(t, srv, herdID, "lint", recipeAPI{Command: "exit 5", Cwd: t.TempDir(), Env: map[string]string{}})
	t0 := time.Now()
	mustCheck(t, w, t0)

	// A pass reads before the open and records after it.
	w.mu.Lock()
	start := w.opens
	w.mu.Unlock()
	observations, err := w.observe(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	openTestMember(t, srv, herdID, m.ID)
	<-served
	w.apply(t0.Add(time.Second), start, observations)

	_, transitions := mustCheck(t, w, t0.Add(2*time.Second))
	if len(transitions) != 1 || transitions[0].Kind != "exited" || *transitions[0].ExitCode != 5 {
		t.Fatalf("an exit right after an open during a pass is still an exit: %+v", transitions)
	}
}

func TestHerdWatcherAndRecentOutputWithExeScroll(t *testing.T) {
	srv, _, _ := newTestServer(t)
	w := manualHerdWatch(srv)
	herdID := createTestHerd(t, srv, "exescroll-herd")

	// Listen on a real unix socket so Alive() reports the session live.
	sock := filepath.Join(sockpath.TempDir(t), "texescroll.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()

	var mu sync.Mutex
	screen := []byte("\x1bc\x1b[3J\x1b[?25hBuilding\r\n\x1b[32mContinue? [y/N] \x1b[0m")
	srv.terminals.exeScrollSnapshot = func(socket string) ([]byte, error) {
		mu.Lock()
		defer mu.Unlock()
		return append([]byte(nil), screen...), nil
	}

	sess := &TerminalSession{
		ID:        "texescroll",
		Command:   "deploy",
		Cwd:       t.TempDir(),
		Socket:    sock,
		Engine:    terminalEngineExeScroll,
		CreatedAt: time.Now().UTC(),
	}
	if err := os.MkdirAll(srv.terminals.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := srv.terminals.writeSession(sess); err != nil {
		t.Fatal(err)
	}

	addBody, _ := json.Marshal(map[string]any{"terminal_id": sess.ID, "label": "deploy"})
	req := httptest.NewRequest("POST", "/api/herds/"+herdID+"/members", bytes.NewReader(addBody))
	req.SetPathValue("herd_id", herdID)
	rec := httptest.NewRecorder()
	srv.handleAddMemberRoute(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("add member: %d %s", rec.Code, rec.Body.String())
	}

	got := getTestMember(t, srv, herdID)
	if got.RecentOutput != "Continue? [y/N]" {
		t.Fatalf("RecentOutput = %q, want %q", got.RecentOutput, "Continue? [y/N]")
	}

	w.quiet = 15 * time.Second
	t0 := time.Now()
	mustCheck(t, w, t0)
	if _, transitions := mustCheck(t, w, t0.Add(10*time.Second)); len(transitions) != 0 {
		t.Fatalf("not quiet long enough yet: %+v", transitions)
	}
	_, transitions := mustCheck(t, w, t0.Add(16*time.Second))
	if len(transitions) != 1 || transitions[0].Kind != "waiting" {
		t.Fatalf("want waiting on exe-scroll prompt, got %+v", transitions)
	}

	mu.Lock()
	screen = []byte("\x1bc\x1b[3JBuilding\r\nContinue? [y/N] y\r\nDeploying 3/9\r\n")
	mu.Unlock()
	if _, transitions := mustCheck(t, w, t0.Add(17*time.Second)); len(transitions) != 0 {
		t.Fatalf("resuming is not an event: %+v", transitions)
	}
	if status := w.snapshot(); len(status.Items) != 0 {
		t.Fatalf("waiting mark did not clear after exe-scroll output resumed: %+v", status)
	}
	got = getTestMember(t, srv, herdID)
	if got.RecentOutput != "Deploying 3/9" {
		t.Fatalf("updated RecentOutput = %q, want %q", got.RecentOutput, "Deploying 3/9")
	}
}
