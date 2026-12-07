package server

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"shelley.exe.dev/dtach"
	"shelley.exe.dev/exescroll"
	"shelley.exe.dev/sockdial"
)

const (
	terminalEngineDtach     = "dtach"
	terminalEngineExeScroll = "exe-scroll"
)

// TerminalSession is the on-disk + in-memory record of a persistent terminal.
// New records are owned by an exe-scroll session server; records without an
// engine field are legacy dtach sessions and remain attachable.
type TerminalSession struct {
	ID      string `json:"id"`
	Command string `json:"command"`
	Cwd     string `json:"cwd"`
	// WorkspaceID owns ordinary terminals. Herd membership, when present,
	// temporarily supersedes this owner without losing the terminal's origin.
	WorkspaceID string `json:"workspace_id,omitempty"`
	Socket      string `json:"socket"`
	LogFile     string `json:"log_file"`
	PID         int    `json:"pid"`
	// Engine is omitted on records created by Shelley versions that only used
	// dtach. An empty value therefore means dtach for compatibility.
	Engine string `json:"engine,omitempty"`
	// ConversationID is the conversation that owns this terminal. Empty means
	// global: the terminal is visible in every conversation. Records written
	// before scoping existed unmarshal with an empty value and so read as
	// global. On the wire this is represented as null (see terminalDTO); the
	// "" <-> null conversion happens only in terminalDTO and in the scope
	// handler.
	ConversationID string `json:"conversation_id"`
	// CloseOnExit closes the UI tab on a confirmed child exit, regardless of code.
	CloseOnExit bool      `json:"close_on_exit"`
	CreatedAt   time.Time `json:"created_at"`
}

// SpawnerFunc starts the legacy dtach server used by tests and compatibility
// sessions. Production sessions use the embedded exe-scroll binary.
type SpawnerFunc func(socket, logFile, cwd, command string, cols, rows uint16, extraEnv []string) (pid int, err error)

// TerminalSessions tracks persistent terminal sessions on disk.
type TerminalSessions struct {
	dir                     string // root directory holding per-session files
	exe                     string // path to the shelley executable (for re-exec)
	logger                  *slog.Logger
	spawner                 SpawnerFunc
	exeScrollCommand        func(args ...string) *exec.Cmd
	exeScrollSnapshot       func(socket string) ([]byte, error)
	exeScrollProcessCommand func(pid int, want string, max time.Duration) (string, error)
	signalProcess           func(pid int, sig syscall.Signal) error
	exeScrollGrace          time.Duration
	exeScrollKillTimeout    time.Duration
	waitForPID              func(path string, max time.Duration) (int, error)
	probe                   func(path string) (bytes, inodes uint64, err error)
	mu                      sync.Mutex
	sessions                map[string]*TerminalSession
	// attachMu serializes attachOrSpawn for the duration of socket-stat /
	// spawn so concurrent reconnects for the same id don't double-spawn.
	attachMu sync.Mutex
}

// NewTerminalSessions opens a sessions directory and reaps any stale records
// left over from previous runs. The directory is created on first Spawn, so
// a server that never opens a terminal leaves nothing on disk.
func NewTerminalSessions(dir string, logger *slog.Logger) (*TerminalSessions, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("terminals: locate shelley executable: %w", err)
	}
	ts := &TerminalSessions{
		dir:                     dir,
		exe:                     exe,
		logger:                  logger,
		exeScrollSnapshot:       exescroll.Snapshot,
		exeScrollProcessCommand: waitForProcessCommand,
		signalProcess:           syscall.Kill,
		exeScrollGrace:          5 * time.Second,
		exeScrollKillTimeout:    2 * time.Second,
		sessions:                make(map[string]*TerminalSession),
	}
	ts.exeScrollCommand = func(args ...string) *exec.Cmd {
		return exec.Command(ts.exe, append([]string{"exe-scroll"}, args...)...)
	}
	ts.waitForPID = waitForPIDFile
	ts.probe = diskFree
	ts.scan()
	return ts, nil
}

// SetSpawner overrides the spawn strategy (intended for tests).
func (t *TerminalSessions) SetSpawner(s SpawnerFunc) { t.spawner = s }

// scan loads sessions from disk, dropping any whose socket is dead.
func (t *TerminalSessions) scan() {
	entries, err := os.ReadDir(t.dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		name := e.Name()
		if filepath.Ext(name) != ".json" {
			continue
		}
		id := name[:len(name)-len(".json")]
		data, err := os.ReadFile(filepath.Join(t.dir, name))
		if err != nil {
			continue
		}
		var s TerminalSession
		if err := json.Unmarshal(data, &s); err != nil {
			continue
		}
		if !t.socketAlive(s.Socket) {
			t.removeFiles(id)
			continue
		}
		t.sessions[id] = &s
	}
}

func (t *TerminalSessions) socketAlive(path string) bool {
	if _, err := os.Stat(path); err != nil {
		return false
	}
	// sockdial.Dial (not net.DialTimeout) so a session whose absolute socket
	// path exceeds sun_path -- routine on macOS, where the sessions dir lives
	// under a deep Application Support / var/folders path -- is still detected
	// as alive on restart instead of being reaped as dead.
	conn, err := sockdial.Dial(path, 500*time.Millisecond)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

func (t *TerminalSessions) removeFiles(id string) {
	t.removeFilesExceptExit(id)
	os.Remove(t.exitFile(id))
}

func (t *TerminalSessions) removeFilesExceptExit(id string) {
	os.Remove(filepath.Join(t.dir, id+".json"))
	os.Remove(filepath.Join(t.dir, id+".sock"))
	os.Remove(filepath.Join(t.dir, id+".log"))
	os.Remove(t.serverPIDFile(id))
}

func (t *TerminalSessions) serverPIDFile(id string) string {
	return filepath.Join(t.dir, id+".pid")
}

func (t *TerminalSessions) exitFile(id string) string {
	return filepath.Join(t.dir, id+".exit")
}

// List returns a snapshot of known live sessions, oldest first.
func (t *TerminalSessions) List() []*TerminalSession {
	t.Prune()
	t.mu.Lock()
	out := make([]*TerminalSession, 0, len(t.sessions))
	for _, s := range t.sessions {
		out = append(out, s)
	}
	t.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out
}

// Prune removes records whose detached dtach process is no longer reachable.
// It runs on every list so sessions that die after Shelley startup do not
// remain indefinitely in the browser or on disk.
func (t *TerminalSessions) Prune() {
	t.mu.Lock()
	sessions := make([]*TerminalSession, 0, len(t.sessions))
	for _, session := range t.sessions {
		sessions = append(sessions, session)
	}
	t.mu.Unlock()
	for _, session := range sessions {
		if !t.socketAlive(session.Socket) {
			t.Forget(session.ID)
		}
	}
}

// Get returns a session by ID, or nil.
func (t *TerminalSessions) Get(id string) *TerminalSession {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.sessions[id]
}

// terminalCwd returns cwd if it names an existing directory. Otherwise
// (empty, deleted, or not a directory) it returns the server's working
// directory, or / if that is unavailable.
func terminalCwd(cwd string) string {
	if isDir(cwd) {
		return cwd
	}
	if wd, err := os.Getwd(); err == nil {
		return wd
	}
	return "/"
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// errTerminalDiskFull reports that the disk is too full to record a
// persistent session.
var errTerminalDiskFull = errors.New("terminals: disk full")

// Below these, Spawn refuses with errTerminalDiskFull. A session needs only
// a few tiny files, but each failing write surfaces as a confusing timeout
// or partial cleanup error.
const (
	terminalMinFreeBytes  = 1 << 20
	terminalMinFreeInodes = 64
)

// diskFree reports the space and inodes available to unprivileged users on
// the filesystem holding path. Filesystems that allocate inodes dynamically
// report none in total; their inodes count as unlimited.
func diskFree(path string) (bytes, inodes uint64, err error) {
	var stat unix.Statfs_t
	if err := unix.Statfs(path, &stat); err != nil {
		return 0, 0, fmt.Errorf("statfs %q: %w", path, err)
	}
	inodes = math.MaxUint64
	if stat.Files > 0 {
		inodes = stat.Ffree
	}
	return stat.Bavail * uint64(stat.Bsize), inodes, nil
}

// diskFull reports whether the sessions directory's filesystem is out of
// space or inodes. Until Spawn creates the directory, its parent stands in.
// A failed probe reports false and lets Spawn fail on its own terms.
func (t *TerminalSessions) diskFull() bool {
	path := t.dir
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		path = filepath.Dir(path)
	}
	bytes, inodes, err := t.probe(path)
	return err == nil && (bytes < terminalMinFreeBytes || inodes < terminalMinFreeInodes)
}

// Spawn launches a new persistent session and immediately attaches to it.
// Production sessions use exe-scroll; tests can set a legacy dtach spawner.
// It fails with errTerminalDiskFull when the disk is too full to persist.
func (t *TerminalSessions) Spawn(command, cwd, conversationID, workspaceID string, closeOnExit bool, cols, rows uint16, extraEnv []string) (*TerminalSession, terminalClient, error) {
	if command == "" {
		return nil, nil, errors.New("terminals: empty command")
	}
	if t.diskFull() {
		return nil, nil, errTerminalDiskFull
	}
	cwd = terminalCwd(cwd)
	if err := os.MkdirAll(t.dir, 0o700); err != nil {
		return nil, nil, fmt.Errorf("terminals: mkdir %s: %w", t.dir, err)
	}
	id, err := newTerminalID()
	if err != nil {
		return nil, nil, err
	}
	env := append([]string(nil), extraEnv...)
	env = append(env, "SHELLEY_TERMINAL_ID="+id)
	if t.spawner != nil {
		return t.spawnDtach(id, command, cwd, conversationID, workspaceID, closeOnExit, cols, rows, env)
	}
	return t.spawnExeScroll(id, command, cwd, conversationID, workspaceID, closeOnExit, cols, rows, env)
}

// SpawnForWorkspace launches an ordinary terminal owned by workspaceID.
func (t *TerminalSessions) SpawnForWorkspace(workspaceID, command, cwd string, cols, rows uint16, extraEnv []string) (*TerminalSession, terminalClient, error) {
	return t.Spawn(command, cwd, "", workspaceID, false, cols, rows, extraEnv)
}

func (t *TerminalSessions) spawnDtach(id, command, cwd, conversationID, workspaceID string, closeOnExit bool, cols, rows uint16, env []string) (*TerminalSession, terminalClient, error) {
	socket := filepath.Join(t.dir, id+".sock")
	logFile := filepath.Join(t.dir, id+".log")
	pid, err := t.spawner(socket, logFile, cwd, command, cols, rows, env)
	if err != nil {
		return nil, nil, err
	}
	dc, err := attachWithRetry(socket, 3*time.Second)
	if err != nil {
		return nil, nil, fmt.Errorf("terminals: attach freshly spawned dtach session: %w", err)
	}
	client := &dtachTerminalClient{client: dc}
	sess := &TerminalSession{
		ID:             id,
		Command:        command,
		Cwd:            cwd,
		WorkspaceID:    workspaceID,
		Socket:         socket,
		LogFile:        logFile,
		PID:            pid,
		ConversationID: conversationID,
		CloseOnExit:    closeOnExit,
		CreatedAt:      time.Now().UTC(),
	}
	if err := t.writeSession(sess); err != nil {
		client.Close()
		return nil, nil, err
	}
	t.logger.Info("spawned persistent terminal", "engine", terminalEngineDtach, "id", id, "cwd", cwd, "pid", pid, "conversation_id", conversationID, "workspace_id", workspaceID)
	return sess, client, nil
}

const exeScrollCommandWrapper = `
umask 077
pid_tmp="$2.tmp.$$"
printf '%s\n' "$PPID" > "$pid_tmp" || exit 125
mv -f "$pid_tmp" "$2" || exit 125
bash --login -c "$1"
status=$?
exit_tmp="$3.tmp.$$"
printf '%s\n' "$status" > "$exit_tmp" || exit 125
mv -f "$exit_tmp" "$3" || exit 125
exit "$status"
`

func (t *TerminalSessions) spawnExeScroll(id, command, cwd, conversationID, workspaceID string, closeOnExit bool, cols, rows uint16, extraEnv []string) (*TerminalSession, terminalClient, error) {
	socket := filepath.Join(t.dir, id+".sock")
	pidFile := t.serverPIDFile(id)
	exitFile := t.exitFile(id)
	cmd := t.exeScrollCommand(
		socket,
		"--",
		"sh", "-c", exeScrollCommandWrapper,
		"shelley-exe-scroll", command, pidFile, exitFile,
	)
	cmd.Dir = cwd
	cmd.Env = terminalEnvironment(cmd.Environ(), extraEnv)
	if err := exescroll.ConfigureCommand(cmd); err != nil {
		return nil, nil, fmt.Errorf("terminals: share embedded exe-scroll: %w", err)
	}
	client, err := newExeScrollPTYClient(cmd, cols, rows, exitFile)
	if err != nil {
		return nil, nil, err
	}
	pid, err := t.waitForPID(pidFile, 3*time.Second)
	if err != nil {
		cleanupErr := t.terminateSpawnedExeScroll(socket, pid)
		client.Close()
		if cleanupErr == nil {
			t.removeFiles(id)
		}
		return nil, nil, errors.Join(
			fmt.Errorf("terminals: start exe-scroll session: %w", err),
			cleanupErr,
		)
	}
	sess := &TerminalSession{
		ID:             id,
		Command:        command,
		Cwd:            cwd,
		WorkspaceID:    workspaceID,
		Socket:         socket,
		PID:            pid,
		Engine:         terminalEngineExeScroll,
		ConversationID: conversationID,
		CloseOnExit:    closeOnExit,
		CreatedAt:      time.Now().UTC(),
	}
	if err := t.writeSession(sess); err != nil {
		cleanupErr := t.killExeScroll(sess, false)
		client.Close()
		if cleanupErr == nil {
			t.removeFiles(id)
		}
		return nil, nil, errors.Join(err, cleanupErr)
	}
	t.logger.Info("spawned persistent terminal", "engine", terminalEngineExeScroll, "id", id, "cwd", cwd, "pid", pid, "conversation_id", conversationID, "workspace_id", workspaceID)
	return sess, client, nil
}

func terminalEnvironment(base, extra []string) []string {
	env := append(base, extra...)
	out := env[:0]
	for _, value := range env {
		if strings.HasPrefix(value, "TERM=") || strings.HasPrefix(value, "COLORTERM=") {
			continue
		}
		out = append(out, value)
	}
	return append(out, "TERM=xterm-256color", "COLORTERM=truecolor")
}

func waitForPIDFile(path string, max time.Duration) (int, error) {
	deadline := time.Now().Add(max)
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		data, err := os.ReadFile(path)
		if err == nil {
			pid, parseErr := strconv.Atoi(strings.TrimSpace(string(data)))
			if parseErr != nil || pid <= 0 {
				return 0, fmt.Errorf("invalid server pid %q", strings.TrimSpace(string(data)))
			}
			return pid, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return 0, err
		}
		if time.Now().After(deadline) {
			return 0, fmt.Errorf("timed out waiting for server pid")
		}
		<-ticker.C
	}
}

// writeSession persists a session record and then publishes it in memory. The
// JSON is written to a temp file in the sessions dir and renamed over the
// record so a crash mid-write can never leave a truncated file, and the
// in-memory map is only updated once the durable write succeeded.
func (t *TerminalSessions) writeSession(sess *TerminalSession) error {
	data, err := json.MarshalIndent(sess, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(t.dir, sess.ID+".json.*")
	if err != nil {
		return fmt.Errorf("terminals: create temp record: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("terminals: write temp record: %w", err)
	}
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("terminals: chmod temp record: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("terminals: close temp record: %w", err)
	}
	if err := os.Rename(tmpName, filepath.Join(t.dir, sess.ID+".json")); err != nil {
		return fmt.Errorf("terminals: rename record: %w", err)
	}

	t.mu.Lock()
	t.sessions[sess.ID] = sess
	t.mu.Unlock()
	return nil
}

// ErrNoSuchTerminal reports that a terminal id is not known.
var ErrNoSuchTerminal = errors.New("terminals: unknown terminal id")

// SetConversationID re-scopes a terminal. An empty conversationID makes the
// terminal global. Returns the updated record.
func (t *TerminalSessions) SetConversationID(id, conversationID string) (*TerminalSession, error) {
	t.mu.Lock()
	cur := t.sessions[id]
	t.mu.Unlock()
	if cur == nil {
		return nil, ErrNoSuchTerminal
	}
	// Copy so a failed write leaves the in-memory record untouched.
	updated := *cur
	updated.ConversationID = conversationID
	if err := t.writeSession(&updated); err != nil {
		return nil, err
	}
	return &updated, nil
}

// GlobalizeConversation re-scopes every terminal owned by conversationID to
// global. Used when a conversation is permanently deleted so its terminals
// remain reachable rather than pointing at a conversation that no longer
// exists.
func (t *TerminalSessions) GlobalizeConversation(conversationID string) error {
	if conversationID == "" {
		return nil
	}
	for _, s := range t.List() {
		if s.ConversationID != conversationID {
			continue
		}
		if _, err := t.SetConversationID(s.ID, ""); err != nil && !errors.Is(err, ErrNoSuchTerminal) {
			return err
		}
	}
	return nil
}

func (t *TerminalSessions) Attach(sess *TerminalSession, cols, rows uint16) (terminalClient, error) {
	switch sess.Engine {
	case "", terminalEngineDtach:
		client, err := dtach.Attach(sess.Socket)
		if err != nil {
			return nil, err
		}
		return &dtachTerminalClient{client: client}, nil
	case terminalEngineExeScroll:
		client, err := exescroll.Attach(sess.Socket, t.exitFile(sess.ID), cols, rows)
		if err != nil {
			return nil, err
		}
		return &exeScrollTerminalClient{client: client}, nil
	default:
		return nil, fmt.Errorf("terminals: unknown engine %q", sess.Engine)
	}
}

// attachWithRetry repeatedly tries to dial the dtach socket for up to the
// given deadline. Sub-process spawns can race ahead of accept(), so a brief
// retry loop avoids spurious failures.
func attachWithRetry(socket string, max time.Duration) (*dtach.Client, error) {
	deadline := time.Now().Add(max)
	var lastErr error
	for {
		dc, err := dtach.Attach(socket)
		if err == nil {
			return dc, nil
		}
		lastErr = err
		if time.Now().After(deadline) {
			return nil, lastErr
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Kill terminates the session (SIGTERM the dtach server group) and removes
// its on-disk files. Equivalent to KillMode(id, false).
func (t *TerminalSessions) Kill(id string) error {
	return t.KillMode(id, false)
}

// KillMode terminates a session. force=false sends SIGTERM, waits up to 5s
// for socket death, then escalates to SIGKILL. force=true sends SIGKILL
// immediately. The terminal record is removed only after death is observed.
// If the process group does not exit, the session is left in place and an
// error is returned so callers can report failure.
func (t *TerminalSessions) KillMode(id string, force bool) error {
	t.mu.Lock()
	s := t.sessions[id]
	t.mu.Unlock()
	if s == nil {
		return nil
	}
	switch s.Engine {
	case terminalEngineExeScroll:
		if err := t.killExeScroll(s, force); err != nil {
			return err
		}
	case "", terminalEngineDtach:
		// In-process test spawner reports the test process PID; never signal it.
		self := os.Getpid()
		if s.PID > 0 && s.PID != self {
			sig := syscall.SIGTERM
			if force {
				sig = syscall.SIGKILL
			}
			_ = syscall.Kill(-s.PID, sig)
			waitDeadline := 5 * time.Second
			if force {
				waitDeadline = 2 * time.Second
			}
			if !t.waitSocketDead(s.Socket, waitDeadline) && !force {
				_ = syscall.Kill(-s.PID, syscall.SIGKILL)
				_ = t.waitSocketDead(s.Socket, 2*time.Second)
			}
		} else {
			// No real process group (or in-process serve): drop the socket so
			// listeners exit, then wait briefly for death.
			_ = os.Remove(s.Socket)
			_ = t.waitSocketDead(s.Socket, 2*time.Second)
		}
		if t.socketAlive(s.Socket) {
			return fmt.Errorf("process did not exit")
		}
	default:
		return fmt.Errorf("terminals: unknown engine %q", s.Engine)
	}
	t.mu.Lock()
	if t.sessions[id] == s {
		delete(t.sessions, id)
	}
	t.mu.Unlock()
	t.removeFiles(id)
	return nil
}

func (t *TerminalSessions) waitSocketDead(path string, max time.Duration) bool {
	deadline := time.Now().Add(max)
	for {
		if !t.socketAlive(path) {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// Alive reports whether a terminal id currently has a live socket.
func (t *TerminalSessions) Alive(id string) bool {
	t.mu.Lock()
	s := t.sessions[id]
	t.mu.Unlock()
	if s == nil {
		return false
	}
	if t.socketAlive(s.Socket) {
		return true
	}
	// Observed dead — drop stale record.
	t.Forget(id)
	return false
}

func (t *TerminalSessions) terminateSpawnedExeScroll(socket string, pid int) error {
	if pid <= 0 {
		var err error
		pid, err = findExeScrollServerPID(socket)
		if err != nil {
			return fmt.Errorf("terminals: locate failed exe-scroll session: %w", err)
		}
	}
	return t.killExeScroll(&TerminalSession{PID: pid, Socket: socket, Engine: terminalEngineExeScroll}, false)
}

func findExeScrollServerPID(socket string) (int, error) {
	output, err := exec.Command("ps", "-axo", "pid=,command=").Output()
	if err != nil {
		return 0, err
	}
	want := "exe-scroll: session " + socket
	found := 0
	for _, line := range strings.Split(string(output), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		pid, err := strconv.Atoi(fields[0])
		if err != nil {
			continue
		}
		command := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), fields[0]))
		if command != want {
			continue
		}
		if found != 0 {
			return 0, fmt.Errorf("multiple session servers match %q", socket)
		}
		found = pid
	}
	if found == 0 {
		return 0, fmt.Errorf("no session server matches %q", socket)
	}
	return found, nil
}

func (t *TerminalSessions) killExeScroll(sess *TerminalSession, force bool) error {
	if sess.PID <= 0 {
		if t.socketAlive(sess.Socket) {
			return fmt.Errorf("process did not exit")
		}
		return nil
	}
	if err := t.signalProcess(sess.PID, 0); errors.Is(err, syscall.ESRCH) {
		if t.socketAlive(sess.Socket) {
			return fmt.Errorf("process did not exit")
		}
		return nil
	} else if err != nil {
		return err
	}
	want := "exe-scroll: session " + sess.Socket
	command, err := t.exeScrollProcessCommand(sess.PID, want, time.Second)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ESRCH) {
			if t.socketAlive(sess.Socket) {
				return fmt.Errorf("process did not exit")
			}
			return nil
		}
		return err
	}
	if command != want {
		return fmt.Errorf("terminals: refusing to signal pid %d with command %q", sess.PID, command)
	}
	sig := syscall.SIGTERM
	waitDeadline := t.exeScrollGrace
	if force {
		sig = syscall.SIGKILL
		waitDeadline = t.exeScrollKillTimeout
	}
	if err := t.signalProcess(sess.PID, sig); err != nil && !errors.Is(err, syscall.ESRCH) {
		return err
	}
	if !t.waitExeScrollDead(sess, waitDeadline) && !force {
		if err := t.signalProcess(sess.PID, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
			return err
		}
		_ = t.waitExeScrollDead(sess, t.exeScrollKillTimeout)
	}
	if t.exeScrollAlive(sess) {
		return fmt.Errorf("process did not exit")
	}
	return nil
}

func (t *TerminalSessions) exeScrollAlive(sess *TerminalSession) bool {
	if t.socketAlive(sess.Socket) {
		return true
	}
	if sess.PID <= 0 {
		return false
	}
	err := t.signalProcess(sess.PID, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

func (t *TerminalSessions) waitExeScrollDead(sess *TerminalSession, max time.Duration) bool {
	deadline := time.Now().Add(max)
	for {
		if !t.exeScrollAlive(sess) {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// ObserveOutput returns a change-detection signature and the last non-empty
// plain-text line of output for sess. Production exe-scroll sessions query the
// session's screen snapshot directly; legacy dtach sessions read LogFile.
func (t *TerminalSessions) ObserveOutput(sess *TerminalSession) (sig, lastLine string) {
	if sess == nil {
		return "", ""
	}
	switch sess.Engine {
	case terminalEngineExeScroll:
		raw, err := t.exeScrollSnapshot(sess.Socket)
		if err != nil || len(raw) == 0 {
			return "", ""
		}
		clean := stripANSI(string(raw))
		if strings.TrimSpace(clean) == "" {
			return "", ""
		}
		sum := sha256.Sum256([]byte(clean))
		return fmt.Sprintf("es:%x", sum), lastNonEmptyLine(clean)
	case "", terminalEngineDtach:
		if sess.LogFile == "" {
			return "", ""
		}
		info, err := os.Stat(sess.LogFile)
		if err != nil || info.Size() == 0 {
			return "", ""
		}
		return fmt.Sprintf("log:%d", info.Size()), recentLogOutput(sess.LogFile)
	default:
		return "", ""
	}
}

// RecentOutput returns the last non-empty plain-text line of output for sess.
func (t *TerminalSessions) RecentOutput(sess *TerminalSession) string {
	_, lastLine := t.ObserveOutput(sess)
	return lastLine
}

func recentLogOutput(logFile string) string {
	f, err := os.Open(logFile)
	if err != nil {
		return ""
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.Size() == 0 {
		return ""
	}
	const tailBytes int64 = 4096
	start := info.Size() - tailBytes
	if start < 0 {
		start = 0
	}
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return ""
	}
	data, err := io.ReadAll(io.LimitReader(f, tailBytes))
	if err != nil || len(data) == 0 {
		return ""
	}
	return lastNonEmptyLine(stripANSI(string(data)))
}

// stripANSI removes ANSI/VT escape sequences (CSI, OSC, DCS/PM/APC, charset
// designations, and two-byte ESC sequences) so prompts and recent lines read
// as plain text.
func stripANSI(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if s[i] != '\x1b' {
			b.WriteByte(s[i])
			i++
			continue
		}
		if i+1 >= len(s) {
			break
		}
		switch s[i+1] {
		case '[': // CSI
			i += 2
			for i < len(s) && (s[i] < 0x40 || s[i] > 0x7e) {
				i++
			}
			if i < len(s) {
				i++
			}
		case ']': // OSC (terminated by BEL or ST)
			i += 2
			for i < len(s) {
				if s[i] == '\x07' {
					i++
					break
				}
				if s[i] == '\x1b' && i+1 < len(s) && s[i+1] == '\\' {
					i += 2
					break
				}
				i++
			}
		case 'P', 'X', '^', '_': // DCS, SOS, PM, APC (terminated by ST)
			i += 2
			for i < len(s) {
				if s[i] == '\x1b' && i+1 < len(s) && s[i+1] == '\\' {
					i += 2
					break
				}
				i++
			}
		case '(', ')', '*', '+': // Charset designation
			i += 3
		default: // Two-byte ESC sequence
			i += 2
		}
	}
	return b.String()
}

func lastNonEmptyLine(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	lines := strings.Split(text, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		raw := lines[i]
		if idx := strings.LastIndexByte(raw, '\r'); idx >= 0 {
			if after := strings.TrimSpace(raw[idx+1:]); after != "" {
				raw = raw[idx+1:]
			}
		}
		var b strings.Builder
		for _, r := range raw {
			if r == '\t' || (r >= 32 && r != 127) {
				b.WriteRune(r)
			} else {
				b.WriteByte(' ')
			}
		}
		line := strings.TrimSpace(b.String())
		if line != "" {
			if len(line) > 160 {
				return line[len(line)-160:]
			}
			return line
		}
	}
	return ""
}

func waitForProcessCommand(pid int, want string, max time.Duration) (string, error) {
	deadline := time.Now().Add(max)
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	var last string
	for {
		command, err := processCommand(pid)
		if err == nil {
			last = command
			if command == want {
				return command, nil
			}
		} else if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ESRCH) {
			return "", err
		}
		if time.Now().After(deadline) {
			return last, nil
		}
		<-ticker.C
	}
}

func processCommand(pid int) (string, error) {
	if data, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "cmdline")); err == nil {
		return strings.TrimSpace(strings.ReplaceAll(string(data), "\x00", " ")), nil
	}
	output, err := exec.Command("ps", "-o", "command=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		if errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
			return "", syscall.ESRCH
		}
		return "", fmt.Errorf("terminals: inspect pid %d: %w", pid, err)
	}
	return strings.TrimSpace(string(output)), nil
}

// Forget drops a finished session from memory and disk without signalling it.
// Keep the tiny exit-status file briefly so concurrent attachments can all
// observe the command's status after the shared socket closes.
func (t *TerminalSessions) Forget(id string) {
	t.mu.Lock()
	delete(t.sessions, id)
	t.mu.Unlock()
	t.removeFilesExceptExit(id)
	exitFile := t.exitFile(id)
	time.AfterFunc(time.Minute, func() { _ = os.Remove(exitFile) })
}

// ExitStatus reads the status a finished command's wrapper recorded. It is
// gone when the session was killed, and a minute after Forget.
func (t *TerminalSessions) ExitStatus(id string) (int, error) {
	return exescroll.ReadExitStatus(t.exitFile(id))
}

func newTerminalID() (string, error) {
	var b [9]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	const alphabet = "abcdefghijklmnopqrstuvwxyz0123456789"
	out := make([]byte, len(b))
	for i, v := range b {
		out[i] = alphabet[int(v)%len(alphabet)]
	}
	return "t" + string(out), nil
}

// spawnSubprocess starts `shelley dtach new` as an out-of-process child so
// it survives shelley restarts (Setsid keeps it detached in its own session).
func (t *TerminalSessions) spawnSubprocess(socket, logFile, cwd, command string, cols, rows uint16, extraEnv []string) (int, error) {
	logF, err := os.OpenFile(logFile, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return 0, fmt.Errorf("terminals: open log: %w", err)
	}
	defer logF.Close()

	args := []string{
		"dtach", "new",
		"-s", socket,
		"-cwd", cwd,
		"-cols", fmt.Sprintf("%d", cols),
		"-rows", fmt.Sprintf("%d", rows),
		"--",
		"bash", "--login", "-c", command,
	}
	cmd := exec.Command(t.exe, args...)
	if len(extraEnv) > 0 {
		cmd.Env = append(os.Environ(), extraEnv...)
	}
	cmd.Stdin = nil
	cmd.Stdout = logF
	cmd.Stderr = logF
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return 0, fmt.Errorf("terminals: start dtach: %w", err)
	}
	// Waiting for the listener to come up is the caller's job (attachWithRetry).
	// Reap the child in the background so it does not become a zombie when it
	// exits. The PID is captured first so spawning stays non-blocking. If
	// shelley exits, this goroutine dies and the orphaned child reparents to
	// init, which reaps it.
	pid := cmd.Process.Pid
	go func() { _ = cmd.Wait() }()
	return pid, nil
}

// InProcessSpawner runs the dtach server in a goroutine inside the current
// process. Sessions die when this process exits. Intended for tests; blocks
// until the listener is ready.
func InProcessSpawner(socket, logFile, cwd, command string, cols, rows uint16, extraEnv []string) (int, error) {
	ready := make(chan struct{})
	served := make(chan error, 1)
	go func() {
		served <- dtach.Serve(dtach.ServerOptions{
			SocketPath: socket,
			Command:    "bash",
			Args:       []string{"--login", "-c", command},
			Dir:        cwd,
			Cols:       cols,
			Rows:       rows,
			Env:        extraEnv,
			Ready:      ready,
		})
	}()
	// Watch the serve result as well as the ready signal: a Serve that fails
	// before it listens -- a socket path too long for sun_path, say -- never
	// signals ready, and waiting on ready alone hangs until the test binary's
	// timeout.
	select {
	case <-ready:
	case err := <-served:
		select {
		case <-ready: // raced past ready on its way out; the session did start
		default:
			if err == nil {
				err = errors.New("server exited before listening")
			}
			return 0, fmt.Errorf("terminals: in-process dtach: %w", err)
		}
	}
	return os.Getpid(), nil
}

// LockAttach returns a function that releases the attach mutex. Callers use
// it to serialize the lookup-or-spawn path.
func (t *TerminalSessions) LockAttach() func() {
	t.attachMu.Lock()
	return t.attachMu.Unlock
}
