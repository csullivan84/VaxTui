package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"shelley.exe.dev/db"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func TestTerminalWorkspaceOwnershipAndCleanup(t *testing.T) {
	srv, _, _ := newTestServer(t)
	srv.terminals.SetSpawner(InProcessSpawner)

	workspacePath := t.TempDir()
	workspace, _, err := srv.ensureWorkspace(context.Background(), workspacePath, "terminal-test")
	if err != nil {
		t.Fatalf("create workspace: %v", err)
	}
	owned, ownedClient, err := srv.terminals.SpawnForWorkspace(
		workspace.ID,
		"sleep 60",
		workspacePath,
		80,
		24,
		nil,
	)
	if err != nil {
		t.Fatalf("spawn owned terminal: %v", err)
	}
	_ = ownedClient.Close()
	t.Cleanup(func() { _ = srv.terminals.KillMode(owned.ID, true) })

	loose, looseClient, err := srv.terminals.SpawnForWorkspace(workspace.ID, "sleep 60", workspacePath, 80, 24, nil)
	if err != nil {
		t.Fatalf("spawn loose terminal: %v", err)
	}
	_ = looseClient.Close()

	listReq := httptest.NewRequest(http.MethodGet, "/api/terminals", nil)
	listWriter := httptest.NewRecorder()
	srv.handleTerminalsList(listWriter, listReq)
	if listWriter.Code != http.StatusOK {
		t.Fatalf("list terminals: %d %s", listWriter.Code, listWriter.Body.String())
	}
	var listed []struct {
		ID          string `json:"id"`
		OwnerType   string `json:"owner_type"`
		WorkspaceID string `json:"workspace_id"`
	}
	if err := json.Unmarshal(listWriter.Body.Bytes(), &listed); err != nil {
		t.Fatalf("decode terminal list: %v", err)
	}
	var foundOwned bool
	for _, item := range listed {
		if item.ID == owned.ID {
			foundOwned = true
			if item.OwnerType != "workspace" || item.WorkspaceID != workspace.ID {
				t.Fatalf("owned terminal metadata: %+v", item)
			}
		}
	}
	if !foundOwned {
		t.Fatalf("owned terminal missing from list: %s", listWriter.Body.String())
	}

	looseReq := httptest.NewRequest(http.MethodGet, "/api/terminals/workspace", nil)
	looseWriter := httptest.NewRecorder()
	srv.handleWorkspaceTerminals(looseWriter, looseReq)
	if looseWriter.Code != http.StatusOK || !strings.Contains(looseWriter.Body.String(), loose.ID) || !strings.Contains(looseWriter.Body.String(), owned.ID) {
		t.Fatalf("workspace list: %d %s", looseWriter.Code, looseWriter.Body.String())
	}

	cleanupReq := httptest.NewRequest(http.MethodDelete, "/api/terminals/workspace", nil)
	cleanupWriter := httptest.NewRecorder()
	srv.handleWorkspaceTerminalsDelete(cleanupWriter, cleanupReq)
	if cleanupWriter.Code != http.StatusOK || !strings.Contains(cleanupWriter.Body.String(), loose.ID) {
		t.Fatalf("loose cleanup: %d %s", cleanupWriter.Code, cleanupWriter.Body.String())
	}
	if srv.terminals.Alive(loose.ID) {
		t.Fatalf("loose terminal survived cleanup: %s", loose.ID)
	}
	if srv.terminals.Alive(owned.ID) {
		t.Fatalf("workspace-owned terminal survived workspace cleanup: %s", owned.ID)
	}
}

func testWorkspaceID(t *testing.T, h *TestHarness, path string) string {
	t.Helper()
	if path == "" {
		path = t.TempDir()
	}
	workspace, _, err := h.server.ensureWorkspace(context.Background(), path, "")
	if err != nil {
		t.Fatalf("create terminal workspace: %v", err)
	}
	return workspace.ID
}

func TestExecTerminal_SimpleCommand(t *testing.T) {
	t.Parallel()
	h := NewTestHarness(t)

	mux := http.NewServeMux()
	h.server.RegisterRoutes(mux)
	server := httptest.NewServer(mux)
	defer server.Close()

	// Convert http to ws URL
	workspaceID := testWorkspaceID(t, h, "")
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/api/exec-ws?cmd=echo+hello&workspace_id=" + url.QueryEscape(workspaceID)

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	conn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("Failed to dial websocket: %v", err)
	}
	defer conn.Close(websocket.StatusNormalClosure, "test done")

	// Send init message
	initMsg := ExecMessage{Type: "init", Cols: 80, Rows: 24}
	if err := wsjson.Write(ctx, conn, initMsg); err != nil {
		t.Fatalf("Failed to write init message: %v", err)
	}

	// Read messages until connection closes (server closes after sending exit)
	var output strings.Builder
	var exitCode int = -1

	for {
		var msg ExecMessage
		err := wsjson.Read(ctx, conn, &msg)
		if err != nil {
			// Connection closed - this is expected after exit message
			break
		}

		switch msg.Type {
		case "output":
			data, err := base64.StdEncoding.DecodeString(msg.Data)
			if err == nil {
				output.Write(data)
			}
		case "exit":
			if msg.Data == "0" {
				exitCode = 0
			} else {
				exitCode = 1
			}
			// Don't break here - continue reading until connection is closed
			// to ensure we've received all output
		case "error":
			t.Fatalf("Received error: %s", msg.Data)
		}
	}

	if exitCode != 0 {
		t.Errorf("Expected exit code 0, got %d", exitCode)
	}

	if !strings.Contains(output.String(), "hello") {
		t.Errorf("Expected output to contain 'hello', got: %q", output.String())
	}
}

func TestExecTerminal_FailingCommand(t *testing.T) {
	t.Parallel()
	h := NewTestHarness(t)

	mux := http.NewServeMux()
	h.server.RegisterRoutes(mux)
	server := httptest.NewServer(mux)
	defer server.Close()

	workspaceID := testWorkspaceID(t, h, "")
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/api/exec-ws?cmd=exit+42&workspace_id=" + url.QueryEscape(workspaceID)

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	conn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("Failed to dial websocket: %v", err)
	}
	defer conn.Close(websocket.StatusNormalClosure, "test done")

	// Send init message
	initMsg := ExecMessage{Type: "init", Cols: 80, Rows: 24}
	if err := wsjson.Write(ctx, conn, initMsg); err != nil {
		t.Fatalf("Failed to write init message: %v", err)
	}

	// Read messages until we get exit
	var exitCode string

	for {
		var msg ExecMessage
		err := wsjson.Read(ctx, conn, &msg)
		if err != nil {
			break
		}

		if msg.Type == "exit" {
			exitCode = msg.Data
		}
	}

	if exitCode != "42" {
		t.Errorf("Expected exit code 42, got %q", exitCode)
	}
}

func TestExecTerminal_MissingCmd(t *testing.T) {
	t.Parallel()
	h := NewTestHarness(t)

	mux := http.NewServeMux()
	h.server.RegisterRoutes(mux)
	server := httptest.NewServer(mux)
	defer server.Close()

	// Try without cmd parameter
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/api/exec-ws"

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	_, resp, err := websocket.Dial(ctx, wsURL, nil)
	if err == nil {
		t.Fatal("Expected error for missing cmd parameter")
	}

	if resp != nil && resp.StatusCode != 400 {
		t.Errorf("Expected status 400, got %d", resp.StatusCode)
	}
}

func TestExecTerminal_WorkingDirectory(t *testing.T) {
	t.Parallel()
	h := NewTestHarness(t)

	mux := http.NewServeMux()
	h.server.RegisterRoutes(mux)
	server := httptest.NewServer(mux)
	defer server.Close()

	workspace := t.TempDir()
	workspaceID := testWorkspaceID(t, h, workspace)
	// Reached through a symlink, so PWD shows whether the path is kept as given.
	target := filepath.Join(workspace, "target")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	existing := filepath.Join(workspace, "existing")
	if err := os.Symlink(target, existing); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name     string
		cwdParam []string
		want     string
	}{
		{
			name:     "existing",
			cwdParam: []string{existing},
			want:     existing,
		},
		{
			name:     "omitted",
			cwdParam: nil,
			want:     workspace,
		},
		{
			name:     "empty",
			cwdParam: []string{""},
			want:     workspace,
		},
		{
			name:     "nonexistent",
			cwdParam: []string{filepath.Join(workspace, "does-not-exist")},
			want:     workspace,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// pwd -P resolves symlinks (e.g. macOS /var -> /private/var),
			// so compare it against the resolved path. SHELLEY_CWD is
			// passed through verbatim, and PWD names it as given too.
			wantReal, err := filepath.EvalSymlinks(tc.want)
			if err != nil {
				t.Fatalf("EvalSymlinks(%q): %v", tc.want, err)
			}
			cmd := `echo "pwd=$(pwd -P)"; echo "SHELLEY_CWD=$SHELLEY_CWD"; echo "PWD=$PWD"`
			wsURL := url.URL{
				Scheme:   "ws",
				Host:     server.Listener.Addr().String(),
				Path:     "/api/exec-ws",
				RawQuery: url.Values{"cmd": {cmd}, "cwd": tc.cwdParam, "workspace_id": {workspaceID}}.Encode(),
			}

			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()

			conn, _, err := websocket.Dial(ctx, wsURL.String(), nil)
			if err != nil {
				t.Fatalf("Failed to dial websocket: %v", err)
			}
			defer conn.Close(websocket.StatusNormalClosure, "test done")

			// Send init message
			initMsg := ExecMessage{Type: "init", Cols: 80, Rows: 24}
			if err := wsjson.Write(ctx, conn, initMsg); err != nil {
				t.Fatalf("Failed to write init message: %v", err)
			}

			// Read messages
			var output strings.Builder

			for {
				var msg ExecMessage
				err := wsjson.Read(ctx, conn, &msg)
				if err != nil {
					break
				}

				if msg.Type == "output" {
					data, _ := base64.StdEncoding.DecodeString(msg.Data)
					output.Write(data)
				}
			}

			// Match whole lines so login-shell profile output can't interfere.
			lines := strings.Split(output.String(), "\n")
			for i, l := range lines {
				lines[i] = strings.TrimSpace(l)
			}
			for _, want := range []string{"pwd=" + wantReal, "SHELLEY_CWD=" + tc.want, "PWD=" + tc.want} {
				if !slices.Contains(lines, want) {
					t.Errorf("Expected output line %q, got: %q", want, output.String())
				}
			}
		})
	}
}

func TestExecTerminal_Input(t *testing.T) {
	t.Parallel()
	h := NewTestHarness(t)

	mux := http.NewServeMux()
	h.server.RegisterRoutes(mux)
	server := httptest.NewServer(mux)
	defer server.Close()

	// Use cat which echoes input
	workspaceID := testWorkspaceID(t, h, "")
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/api/exec-ws?cmd=cat&workspace_id=" + url.QueryEscape(workspaceID)

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	conn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("Failed to dial websocket: %v", err)
	}
	defer conn.Close(websocket.StatusNormalClosure, "test done")

	// Send init message
	initMsg := ExecMessage{Type: "init", Cols: 80, Rows: 24}
	if err := wsjson.Write(ctx, conn, initMsg); err != nil {
		t.Fatalf("Failed to write init message: %v", err)
	}

	// Send some input followed by EOF (Ctrl-D)
	inputMsg := ExecMessage{Type: "input", Data: "test input\n"}
	if err := wsjson.Write(ctx, conn, inputMsg); err != nil {
		t.Fatalf("Failed to write input message: %v", err)
	}

	// Send EOF
	eofMsg := ExecMessage{Type: "input", Data: "\x04"} // Ctrl-D
	if err := wsjson.Write(ctx, conn, eofMsg); err != nil {
		t.Fatalf("Failed to write EOF message: %v", err)
	}

	// Read messages
	var output strings.Builder
	var gotExit bool

	for i := 0; i < 20; i++ { // Limit iterations to avoid infinite loop
		var msg ExecMessage
		err := wsjson.Read(ctx, conn, &msg)
		if err != nil {
			break
		}

		switch msg.Type {
		case "output":
			data, _ := base64.StdEncoding.DecodeString(msg.Data)
			output.Write(data)
		case "exit":
			gotExit = true
		}

		if gotExit {
			break
		}
	}

	if !strings.Contains(output.String(), "test input") {
		t.Errorf("Expected output to contain 'test input', got: %q", output.String())
	}
}

func TestExecTerminal_LoginShell(t *testing.T) {
	t.Parallel()
	h := NewTestHarness(t)

	mux := http.NewServeMux()
	h.server.RegisterRoutes(mux)
	server := httptest.NewServer(mux)
	defer server.Close()

	// Test that bash runs as a login shell by checking the login_shell option
	workspaceID := testWorkspaceID(t, h, "")
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/api/exec-ws?cmd=shopt+login_shell+%7C+grep+-q+on+%26%26+echo+login&workspace_id=" + url.QueryEscape(workspaceID)

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	conn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("Failed to dial websocket: %v", err)
	}
	defer conn.Close(websocket.StatusNormalClosure, "test done")

	// Send init message
	initMsg := ExecMessage{Type: "init", Cols: 80, Rows: 24}
	if err := wsjson.Write(ctx, conn, initMsg); err != nil {
		t.Fatalf("Failed to write init message: %v", err)
	}

	// Read messages until connection closes
	var output strings.Builder
	var exitCode int = -1

	for {
		var msg ExecMessage
		err := wsjson.Read(ctx, conn, &msg)
		if err != nil {
			break
		}

		switch msg.Type {
		case "output":
			data, err := base64.StdEncoding.DecodeString(msg.Data)
			if err == nil {
				output.Write(data)
			}
		case "exit":
			if msg.Data == "0" {
				exitCode = 0
			} else {
				exitCode = 1
			}
		case "error":
			t.Fatalf("Received error: %s", msg.Data)
		}
	}

	if exitCode != 0 {
		t.Errorf("Expected exit code 0, got %d", exitCode)
	}

	if !strings.Contains(output.String(), "login") {
		t.Errorf("Expected bash to run as login shell, got: %q", output.String())
	}
}

func TestExecTerminal_ControlCharacters(t *testing.T) {
	t.Parallel()
	h := NewTestHarness(t)

	mux := http.NewServeMux()
	h.server.RegisterRoutes(mux)
	server := httptest.NewServer(mux)
	defer server.Close()

	// Use cat -v which renders control characters as ^X notation.
	// Sending Ctrl-B (\x02) should appear as "^B" in the output.
	workspaceID := testWorkspaceID(t, h, "")
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/api/exec-ws?cmd=cat+-v&workspace_id=" + url.QueryEscape(workspaceID)

	// Generous overall deadline: under heavy CI load the pty spawn + first
	// output can lag well past a second. We bound every Read on this single
	// context rather than a per-read sub-context — with coder/websocket a Read
	// whose context is cancelled fails the whole connection, so the old
	// 200ms-per-read pattern poisoned the socket on the first premature
	// timeout (every later Read then errored, yielding empty output). This
	// loop instead blocks on Read until data arrives or the deadline fires.
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()

	conn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("Failed to dial websocket: %v", err)
	}
	defer conn.Close(websocket.StatusNormalClosure, "test done")

	initMsg := ExecMessage{Type: "init", Cols: 80, Rows: 24}
	if err := wsjson.Write(ctx, conn, initMsg); err != nil {
		t.Fatalf("Failed to write init message: %v", err)
	}

	// Read output until we see ^B (cat -v notation for \x02). Wait for the
	// server's "attached" handshake before sending input so the pty (and
	// cat -v) is guaranteed to be running and won't drop the keystroke.
	var output strings.Builder
	sentInput := false
	for {
		var msg ExecMessage
		if err := wsjson.Read(ctx, conn, &msg); err != nil {
			t.Errorf("Ctrl-B (\\x02) was not delivered through pty (read: %v); cat -v output: %q", err, output.String())
			return
		}
		if msg.Type == "attached" && !sentInput {
			// Send Ctrl-B (\x02) followed by newline to flush the line buffer.
			if err := wsjson.Write(ctx, conn, ExecMessage{Type: "input", Data: "\x02\n"}); err != nil {
				t.Fatalf("Failed to write input: %v", err)
			}
			sentInput = true
			continue
		}
		if msg.Type == "output" {
			data, _ := base64.StdEncoding.DecodeString(msg.Data)
			output.Write(data)
		}
		if strings.Contains(output.String(), "^B") {
			return // success
		}
	}
}

// TestExecTerminal_ShelleyEnvVars confirms the websocket spawner exposes
// SHELLEY_CONVERSATION_ID, SHELLEY_MODEL, SHELLEY_USER_EMAIL, SHELLEY_CWD, and
// SHELLEY_TERMINAL_ID to the spawned command. These are how `!` shell
// commands (and persistent terminals) learn what conversation they belong to.
func TestExecTerminal_ShelleyEnvVars(t *testing.T) {
	t.Parallel()
	h := NewTestHarness(t)

	mux := http.NewServeMux()
	h.server.RegisterRoutes(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	cwd := t.TempDir()
	cmd := `printf 'CID=%s SLUG=%s MODEL=%s EMAIL=%s CWD=%s TID=%s PORT=%s URL=%s\n' "$SHELLEY_CONVERSATION_ID" "$SHELLEY_CONVERSATION_SLUG" "$SHELLEY_MODEL" "$SHELLEY_USER_EMAIL" "$SHELLEY_CWD" "$SHELLEY_TERMINAL_ID" "$SHELLEY_PORT" "$SHELLEY_URL"`
	// Create a real conversation with a known slug so SHELLEY_CONVERSATION_SLUG
	// gets populated via the DB lookup in handleExecWS.
	slug := "demo-slug"
	conv, err := h.db.CreateConversation(t.Context(), &slug, true, nil, nil, db.ConversationOptions{})
	if err != nil {
		t.Fatalf("create conversation: %v", err)
	}

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") +
		"/api/exec-ws?cmd=" + url.QueryEscape(cmd) +
		"&cwd=" + url.QueryEscape(cwd) +
		"&workspace_id=" + url.QueryEscape(testWorkspaceID(t, h, cwd)) +
		"&conversation_id=" + url.QueryEscape(conv.ConversationID) +
		"&model=predictable"

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	// Force a known listenPort so SHELLEY_PORT/URL are populated even when
	// running through httptest (which doesn't go through s.Start).
	h.server.listenPort = 12345

	header := http.Header{}
	header.Set("X-ExeDev-Email", "alice@example.com")
	conn, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{HTTPHeader: header})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close(websocket.StatusNormalClosure, "test done")

	if err := wsjson.Write(ctx, conn, ExecMessage{Type: "init", Cols: 80, Rows: 24}); err != nil {
		t.Fatalf("init: %v", err)
	}

	var output strings.Builder
	for {
		var msg ExecMessage
		if err := wsjson.Read(ctx, conn, &msg); err != nil {
			break
		}
		if msg.Type == "output" {
			data, _ := base64.StdEncoding.DecodeString(msg.Data)
			output.Write(data)
		}
		if msg.Type == "exit" {
			// keep reading until close to drain any output frames
		}
	}

	got := output.String()
	want := []string{
		"CID=" + conv.ConversationID,
		"SLUG=demo-slug",
		"MODEL=predictable",
		"EMAIL=alice@example.com",
		"CWD=" + cwd,
		"TID=t", // terminal ids are prefixed with 't'
		"PORT=12345",
		"URL=http://localhost:12345",
	}
	for _, w := range want {
		if !strings.Contains(got, w) {
			t.Errorf("missing %q in output: %q", w, got)
		}
	}
}

// A terminal whose workspace directory is gone is refused rather than started
// outside the workspace.
func TestExecTerminal_MissingWorkspaceDirectory(t *testing.T) {
	t.Parallel()
	h := NewTestHarness(t)
	mux := http.NewServeMux()
	h.server.RegisterRoutes(mux)
	server := httptest.NewServer(mux)
	defer server.Close()

	workspace := t.TempDir()
	workspaceID := testWorkspaceID(t, h, workspace)
	if err := os.Remove(workspace); err != nil {
		t.Fatal(err)
	}
	wsURL := url.URL{
		Scheme:   "ws",
		Host:     server.Listener.Addr().String(),
		Path:     "/api/exec-ws",
		RawQuery: url.Values{"cmd": {"pwd"}, "workspace_id": {workspaceID}}.Encode(),
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, wsURL.String(), nil)
	if err != nil {
		t.Fatalf("Failed to dial websocket: %v", err)
	}
	defer conn.Close(websocket.StatusNormalClosure, "test done")
	if err := wsjson.Write(ctx, conn, ExecMessage{Type: "init", Cols: 80, Rows: 24}); err != nil {
		t.Fatal(err)
	}
	var msg ExecMessage
	if err := wsjson.Read(ctx, conn, &msg); err != nil {
		t.Fatal(err)
	}
	if msg.Type != "error" || !strings.Contains(msg.Data, "workspace directory does not exist") {
		t.Fatalf("got %+v, want a missing workspace directory error", msg)
	}
}
