package server

import (
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"shelley.exe.dev/exescroll"
)

// processExists uses the portable Unix signal 0 probe. It remains true for a
// zombie until Wait reaps it, then becomes false on both macOS and Linux.
func processExists(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}

func TestForgetRetainsExitStatusForConcurrentAttachments(t *testing.T) {
	ts, err := NewTerminalSessions(t.TempDir(), slog.New(slog.NewTextHandler(os.Stderr, nil)))
	if err != nil {
		t.Fatal(err)
	}
	id := "tfinished"
	exitFile := ts.exitFile(id)
	if err := os.WriteFile(exitFile, []byte("42\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ts.sessions[id] = &TerminalSession{ID: id, Engine: terminalEngineExeScroll}
	ts.Forget(id)
	if _, err := os.Stat(exitFile); err != nil {
		t.Fatalf("exit status removed before other attachments could read it: %v", err)
	}
	if code, err := exescroll.ReadExitStatus(exitFile); err != nil || code != 42 {
		t.Fatalf("retained exit status = %d, %v", code, err)
	}
	os.Remove(exitFile)
}

func TestKillExeScrollKeepsRecordWhenPIDValidationFails(t *testing.T) {
	t.Parallel()
	ts, err := NewTerminalSessions(t.TempDir(), slog.New(slog.NewTextHandler(os.Stderr, nil)))
	if err != nil {
		t.Fatal(err)
	}
	sess := &TerminalSession{
		ID:     "tvalidation",
		Socket: filepath.Join(ts.dir, "tvalidation.sock"),
		PID:    os.Getpid(),
		Engine: terminalEngineExeScroll,
	}
	if err := ts.writeSession(sess); err != nil {
		t.Fatal(err)
	}
	if err := ts.Kill(sess.ID); err == nil {
		t.Fatal("Kill succeeded despite PID title mismatch")
	}
	if ts.Get(sess.ID) == nil {
		t.Fatal("failed Kill removed the in-memory session")
	}
	if _, err := os.Stat(filepath.Join(ts.dir, sess.ID+".json")); err != nil {
		t.Fatalf("failed Kill removed the session record: %v", err)
	}
}

func TestTerminalSessionKillExeScrollForceSendsSIGKILLImmediately(t *testing.T) {
	t.Parallel()
	ts, err := NewTerminalSessions(t.TempDir(), slog.New(slog.NewTextHandler(os.Stderr, nil)))
	if err != nil {
		t.Fatal(err)
	}
	sess := &TerminalSession{
		ID:     "tforce",
		Socket: filepath.Join(ts.dir, "tforce.sock"),
		PID:    424242,
		Engine: terminalEngineExeScroll,
	}
	if err := ts.writeSession(sess); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ts.serverPIDFile(sess.ID), []byte("424242\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sess.Socket, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	alive := true
	var signals []syscall.Signal
	ts.exeScrollProcessCommand = func(pid int, want string, max time.Duration) (string, error) {
		return want, nil
	}
	ts.signalProcess = func(pid int, sig syscall.Signal) error {
		mu.Lock()
		defer mu.Unlock()
		if !alive {
			return syscall.ESRCH
		}
		if sig == 0 {
			return nil
		}
		signals = append(signals, sig)
		if sig == syscall.SIGKILL {
			alive = false
		}
		return nil
	}

	if err := ts.KillMode(sess.ID, true); err != nil {
		t.Fatalf("KillMode(force=true) failed: %v", err)
	}
	if len(signals) != 1 || signals[0] != syscall.SIGKILL {
		t.Fatalf("signals = %v, want [SIGKILL]", signals)
	}
	if ts.Get(sess.ID) != nil {
		t.Fatal("session still in memory after KillMode")
	}
	for _, path := range []string{filepath.Join(ts.dir, sess.ID+".json"), ts.serverPIDFile(sess.ID), sess.Socket} {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s still exists after KillMode: %v", path, err)
		}
	}
}

func TestTerminalSessionKillExeScrollGracefulEscalatesToSIGKILL(t *testing.T) {
	t.Parallel()
	ts, err := NewTerminalSessions(t.TempDir(), slog.New(slog.NewTextHandler(os.Stderr, nil)))
	if err != nil {
		t.Fatal(err)
	}
	ts.exeScrollGrace = 30 * time.Millisecond
	ts.exeScrollKillTimeout = 200 * time.Millisecond

	sess := &TerminalSession{
		ID:     "tescalate",
		Socket: filepath.Join(ts.dir, "tescalate.sock"),
		PID:    434343,
		Engine: terminalEngineExeScroll,
	}
	if err := ts.writeSession(sess); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ts.serverPIDFile(sess.ID), []byte("434343\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	alive := true
	var signals []syscall.Signal
	var jsonExistsAtSIGKILL bool
	ts.exeScrollProcessCommand = func(pid int, want string, max time.Duration) (string, error) {
		return want, nil
	}
	ts.signalProcess = func(pid int, sig syscall.Signal) error {
		mu.Lock()
		defer mu.Unlock()
		if !alive {
			return syscall.ESRCH
		}
		if sig == 0 {
			return nil
		}
		signals = append(signals, sig)
		if sig == syscall.SIGKILL {
			_, statErr := os.Stat(filepath.Join(ts.dir, sess.ID+".json"))
			jsonExistsAtSIGKILL = statErr == nil
			alive = false
		}
		return nil
	}

	if err := ts.KillMode(sess.ID, false); err != nil {
		t.Fatalf("KillMode(force=false) failed: %v", err)
	}
	if len(signals) != 2 || signals[0] != syscall.SIGTERM || signals[1] != syscall.SIGKILL {
		t.Fatalf("signals = %v, want [SIGTERM SIGKILL]", signals)
	}
	if !jsonExistsAtSIGKILL {
		t.Fatal("session record was removed before process death")
	}
	if _, err := os.Stat(filepath.Join(ts.dir, sess.ID+".json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("session record still exists after escalation: %v", err)
	}
}

func TestTerminalSessionKillExeScrollLeavesRecordWhenProcessSurvivesSIGKILL(t *testing.T) {
	t.Parallel()
	ts, err := NewTerminalSessions(t.TempDir(), slog.New(slog.NewTextHandler(os.Stderr, nil)))
	if err != nil {
		t.Fatal(err)
	}
	ts.exeScrollKillTimeout = 30 * time.Millisecond

	sess := &TerminalSession{
		ID:     "tstuck",
		Socket: filepath.Join(ts.dir, "tstuck.sock"),
		PID:    444444,
		Engine: terminalEngineExeScroll,
	}
	if err := ts.writeSession(sess); err != nil {
		t.Fatal(err)
	}
	ts.exeScrollProcessCommand = func(pid int, want string, max time.Duration) (string, error) {
		return want, nil
	}
	ts.signalProcess = func(pid int, sig syscall.Signal) error {
		return nil // stays alive forever
	}

	err = ts.KillMode(sess.ID, true)
	if err == nil || !strings.Contains(err.Error(), "did not exit") {
		t.Fatalf("KillMode err = %v, want process did not exit", err)
	}
	if ts.Get(sess.ID) == nil {
		t.Fatal("failed KillMode removed in-memory session")
	}
	if _, err := os.Stat(filepath.Join(ts.dir, sess.ID+".json")); err != nil {
		t.Fatalf("failed KillMode removed session record: %v", err)
	}
}

func TestTerminalSessionObserveAndRecentOutputExeScroll(t *testing.T) {
	t.Parallel()
	ts, err := NewTerminalSessions(t.TempDir(), slog.New(slog.NewTextHandler(os.Stderr, nil)))
	if err != nil {
		t.Fatal(err)
	}
	var screen []byte
	ts.exeScrollSnapshot = func(socket string) ([]byte, error) {
		return screen, nil
	}
	sess := &TerminalSession{
		ID:     "tsnap",
		Socket: filepath.Join(ts.dir, "tsnap.sock"),
		Engine: terminalEngineExeScroll,
	}

	// Empty ANSI-only screen produces no output signature or line.
	screen = []byte("\x1bc\x1b[3J\x1b[?25h\x1b]4;0;rgb:1d/1f/21\x1b\\\x1b[0m\x1b[1;1H")
	if sig, line := ts.ObserveOutput(sess); sig != "" || line != "" {
		t.Fatalf("empty screen = (%q, %q), want empty", sig, line)
	}

	// ANSI-colored prompt is stripped cleanly.
	screen = []byte("\x1bc\x1b[3J\x1b[?25h\x1b]4;0;rgb:1d/1f/21\x1b\\Building\r\n\x1b[32mContinue? [y/N] \x1b[0m\x1b[2;17H")
	sig1, line1 := ts.ObserveOutput(sess)
	if sig1 == "" || line1 != "Continue? [y/N]" {
		t.Fatalf("prompt screen = (%q, %q), want non-empty sig and %q", sig1, line1, "Continue? [y/N]")
	}
	if got := ts.RecentOutput(sess); got != "Continue? [y/N]" {
		t.Fatalf("RecentOutput = %q, want %q", got, "Continue? [y/N]")
	}

	// New output changes signature and recent line.
	screen = []byte("\x1bc\x1b[3JBuilding\r\nContinue? [y/N] y\r\nDeploying 3/9\r\n\x1b[3;1H")
	sig2, line2 := ts.ObserveOutput(sess)
	if sig2 == "" || sig2 == sig1 || line2 != "Deploying 3/9" {
		t.Fatalf("updated screen = (%q, %q), want new sig (!=%q) and %q", sig2, line2, sig1, "Deploying 3/9")
	}
}

// procState returns the single-character process state from /proc/<pid>/stat
// (e.g. "R", "S", "Z"), or "" if the process no longer exists (fully reaped).
func procState(pid int) string {
	data, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat"))
	if err != nil {
		return ""
	}
	// Format: "pid (comm) state ...". comm may contain spaces/parens, so the
	// state field is the first token after the final ')'.
	s := string(data)
	for i := len(s) - 1; i >= 0; i-- {
		if s[i] == ')' {
			if i+2 < len(s) {
				return string(s[i+2])
			}
			break
		}
	}
	return ""
}

// TestSpawnSubprocessReapsChild verifies that a spawned dtach child that exits
// is reaped rather than left as a zombie. Regression test for the
// Release()-without-Wait() bug that produced "[shelley] <defunct>" processes.
//
// The child here is the true executable from PATH, which exits immediately
// (ignoring the dtach args). With the bug, the child becomes a zombie and stays
// that way for the lifetime of the test process. With the fix, the background
// Wait reaps it and the signal 0 probe reports that it no longer exists.
func TestSpawnSubprocessReapsChild(t *testing.T) {
	dir := t.TempDir()
	ts, err := NewTerminalSessions(dir, slog.New(slog.NewTextHandler(os.Stderr, nil)))
	if err != nil {
		t.Fatalf("NewTerminalSessions: %v", err)
	}
	truePath, err := exec.LookPath("true")
	if err != nil {
		t.Fatalf("find true executable: %v", err)
	}
	ts.exe = truePath

	socket := filepath.Join(dir, "sock")
	logFile := filepath.Join(dir, "log")
	pid, err := ts.spawnSubprocess(socket, logFile, dir, "echo hi", 80, 24, nil)
	if err != nil {
		t.Fatalf("spawnSubprocess: %v", err)
	}
	if pid <= 0 {
		t.Fatalf("expected positive pid, got %d", pid)
	}

	// Poll until the child is fully reaped. A child stuck in the zombie state
	// remains visible to signal 0, so it fails the test.
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if !processExists(pid) {
			return // reaped — success
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("child pid %d was not reaped; state=%q", pid, procState(pid))
}

func TestTerminalListPrunesDeadSessions(t *testing.T) {
	dir := t.TempDir()
	ts, err := NewTerminalSessions(dir, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	session := &TerminalSession{
		ID: "tdead", Socket: filepath.Join(dir, "missing.sock"), LogFile: filepath.Join(dir, "tdead.log"),
	}
	ts.sessions[session.ID] = session
	if got := ts.List(); len(got) != 0 {
		t.Fatalf("dead terminal remained in list: %+v", got)
	}
}

// A server that never opens a terminal must not leave a sessions directory
// behind: tests construct hundreds of servers with throwaway dirs and nothing
// removes them, which once exhausted /tmp inodes on CI.
func TestTerminalSessionsDirCreatedOnFirstSpawn(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "terminals")
	ts, err := NewTerminalSessions(dir, slog.New(slog.NewTextHandler(os.Stderr, nil)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("NewTerminalSessions created %s before any terminal was spawned (stat err=%v)", dir, err)
	}
	ts.SetSpawner(func(socket, logFile, cwd, command string, cols, rows uint16, env []string) (int, error) {
		return 0, errSpawnerCalled
	})
	if _, _, err := ts.Spawn("true", t.TempDir(), "", "", false, 80, 24, nil); !errors.Is(err, errSpawnerCalled) {
		t.Fatalf("Spawn err = %v, want %v", err, errSpawnerCalled)
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		t.Fatalf("Spawn did not create sessions dir %s: %v", dir, err)
	}
}

var errSpawnerCalled = errors.New("spawner called")

func TestNewServerCreatesNoTerminalsDir(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	newTestServer(t)
	if leaked, _ := filepath.Glob(filepath.Join(tmp, "shelley-terminals-*")); len(leaked) > 0 {
		t.Fatalf("NewServer created %v without spawning a terminal", leaked)
	}
}
