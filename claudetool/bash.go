package claudetool

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf8"

	"shelley.exe.dev/claudetool/bashkit"
	"shelley.exe.dev/gitstate"
	"shelley.exe.dev/llm"

	"mvdan.cc/sh/v3/syntax"
)

// PermissionCallback is a function type for checking if a command is allowed to run
type PermissionCallback func(command string) error

// BashTool specifies an llm.Tool for executing shell commands.
type BashTool struct {
	// CheckPermission is called before running any command, if set
	CheckPermission PermissionCallback
	// EnableJITInstall enables just-in-time tool installation for missing commands
	EnableJITInstall bool
	// Jobs is told about commands that outlive BackgroundAfter.
	Jobs BackgroundJobs
	// BackgroundAfter is how long a command runs before it is moved to the
	// background; zero means DefaultBashBackgroundAfter.
	BackgroundAfter time.Duration
	// UserWaiting, if set, reports whether a user message waits for the
	// next model request, and returns a channel closed when that changes.
	// While one waits, a command moves to the background after
	// UserWaitingBackgroundAfter instead, so the model reads it sooner.
	UserWaiting func() (bool, <-chan struct{})
	// UserWaitingBackgroundAfter is how long a command runs, with a user
	// message waiting, before it is moved to the background; zero means
	// DefaultBashUserWaitingBackgroundAfter.
	UserWaitingBackgroundAfter time.Duration
	// WorkingDir is the shared mutable working directory.
	WorkingDir *MutableWorkingDir
	// GitTracker, if set, is told about the directories commands run git in.
	GitTracker *gitstate.Tracker
	// LLMProvider provides access to LLM services for tool validation
	LLMProvider LLMServiceProvider
	// ModelID is the conversation's model, used to pick a workhorse model
	// for tool validation.
	ModelID string
	// Env holds the conversation context exposed to invoked commands as
	// SHELLEY_* environment variables.
	Env ShelleyEnv
	// ReadOnly runs every command in a write sandbox, in the foreground,
	// and stops what it leaves running (see readonly.go).
	ReadOnly bool
	// resourceNotes, if set, appends a note on OOM kills, resource
	// pressure, and a nearly full disk to the output of commands.
	resourceNotes *resourceNotes
	// VM, if set, is where the conversation's work happens: each call
	// names its target, the VM or this host (see VM).
	VM VM
	// HostDir, with a VM, is the working directory here, for commands on
	// this host; WorkingDir is then on the VM.
	HostDir *MutableWorkingDir

	// cdHinted records that the chained-cd hint has been shown. The hint
	// is shown at most once per BashTool, that is, once per conversation:
	// repeating it does not change model behavior, it only adds noise.
	cdHinted atomic.Bool
}

const (
	EnableBashToolJITInstall = true
	NoBashToolJITInstall     = false
)

// DefaultBashBackgroundAfter is how long a bash command runs in the
// foreground before it is moved to the background.
const DefaultBashBackgroundAfter = 60 * time.Second

// DefaultBashUserWaitingBackgroundAfter is how long a bash command runs in
// the foreground, with a user message waiting, before it is moved to the
// background. It lets quick commands finish.
const DefaultBashUserWaitingBackgroundAfter = 5 * time.Second

func (b *BashTool) backgroundAfter() time.Duration {
	if b.BackgroundAfter == 0 {
		return DefaultBashBackgroundAfter
	}
	return b.BackgroundAfter
}

func (b *BashTool) userWaitingBackgroundAfter() time.Duration {
	if b.UserWaitingBackgroundAfter == 0 {
		return DefaultBashUserWaitingBackgroundAfter
	}
	return b.UserWaitingBackgroundAfter
}

// Tool returns an llm.Tool based on b.
func (b *BashTool) Tool() *llm.Tool {
	if b.ReadOnly {
		return b.readOnlyTool()
	}
	return &llm.Tool{
		Name:        bashName,
		Description: strings.TrimSpace(bashDescription),
		InputSchema: llm.MustSchema(targetSchema(bashInputSchema, b.VM)),
		Run:         llm.RunJSON(b.run),
	}
}

// isNoTrailerSet checks if user has disabled co-author trailer via git config.
func isNoTrailerSet() bool {
	out, err := exec.Command("git", "config", "--get", "shelley.no-trailer").Output()
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(out)) == "true"
}

const (
	bashName        = "bash"
	bashDescription = "Executes shell commands via bash --login -c, returning combined stdout/stderr.\n" +
		"For commands like `cd app && make`, call change_dir with path `app`, then bash `make` without cd. " +
		"These calls can share a response. " +
		"Apply this before initial inspections and tests too, including README recipes. " +
		"Skip change_dir if already there.\n\n" +
		`Shell state (cwd, variables, aliases) does not persist.
Commands already start in the working directory; omit redundant cd.
For 'cd dir && ...' or 'cd dir; ...', call change_dir first,
then run the remaining command directly.

After 60s, commands move to the background, and the response's later calls
are skipped. To run independent work at the same time, start it with
background. A background command's output arrives as a new message when it
exits. For long jobs, prefer concise progress in the job log: native counters
or timestamped milestones, not noisy debug output or invented percentages. A
check-in is a cue to inspect progress once. Check the work itself (e.g.
partial file size and modification time); a quiet log need not mean a stall.
Leave healthy work running. If blocked, try one recovery that preserves
completed work and won't duplicate side effects, then verify the result. If
no safe recovery is clear, ask only if a decision is needed. Between notices,
don't poll or sleep; while it runs, only do work that doesn't need its
output; otherwise end your turn.
Do not use &, nohup, or disown.

For servers and watch modes, which never exit, use tmux.

For delayed wakeups or scheduled tasks, use the schedule skill.

Destructive commands (deleting .git, home directories, broad wildcards, etc) require
explicit paths and user confirmation.

Keep commands under a dozen lines, excluding file contents. For complex scripts,
write a file and run it; both can share one call.
`
	// If you modify this, update the termui template for prettier rendering.
	bashInputSchema = `
{
  "type": "object",
  "required": ["command"],
  "properties": {
    "command": {
      "type": "string",
      "description": "Shell to execute"
    },
    "background": {
      "type": "boolean",
      "description": "Start in the background immediately instead of after 60s"
    }
  }
}
`
)

type bashInput struct {
	Command    string `json:"command"`
	Background bool   `json:"background,omitempty"`
	// SSHTarget is required when the conversation has a VM: its name, or
	// "" for this machine.
	SSHTarget *string `json:"ssh_target,omitempty"`
	// vm is the resolved target: nil for this host.
	vm VM
}

// BashDisplayData is the display data sent to the UI for bash tool results.
type BashDisplayData struct {
	WorkingDir string `json:"workingDir"`
	ExitCode   *int   `json:"exitCode,omitempty"`
	// Background is set when the command was moved to the background.
	Background *BashBackgroundDisplay `json:"background,omitempty"`
}

// BashBackgroundDisplay identifies a backgrounded command in the UI.
type BashBackgroundDisplay struct {
	JobID   string `json:"jobId"`
	LogPath string `json:"logPath"`
	PGID    int    `json:"pgid"`
}

func (b *BashTool) run(ctx context.Context, req bashInput) llm.ToolOut {
	if b.ReadOnly && b.VM != nil {
		// Its sandbox exists only on this host, and the work is not here.
		return llm.ErrorfToolOut("this conversation's work is on %s, and a read-only bash runs only on this host, so it cannot check the work there; judge from the evidence and the verify command's result", b.VM.Name())
	}
	vm, err := targetVM(b.VM, req.SSHTarget)
	if err != nil {
		return llm.ErrorToolOut(err)
	}
	req.vm = vm
	wd := b.dirFor(vm)
	if vm != nil {
		// A missing directory there fails there.
		if err := vm.Prepare(ctx); err != nil {
			return llm.ErrorToolOut(err)
		}
	} else if _, err := os.Stat(wd); err != nil {
		if os.IsNotExist(err) {
			return llm.ErrorfToolOut("working directory does not exist: %s (use change_dir to switch to a valid directory)", wd)
		}
		return llm.ErrorfToolOut("cannot access working directory %s: %w", wd, err)
	}

	if b.ReadOnly && req.Background {
		return llm.ErrorToolOut(errReadOnlyBackground)
	}

	// do a quick permissions check (NOT a security barrier)
	err = bashkit.Check(req.Command)
	if err != nil {
		return llm.ErrorToolOut(err)
	}

	// Custom permission callback if set
	if b.CheckPermission != nil {
		if err := b.CheckPermission(req.Command); err != nil {
			return llm.ErrorToolOut(err)
		}
	}

	// Check for missing tools and try to install them if needed, best effort only
	if b.EnableJITInstall && !b.ReadOnly && vm == nil {
		err := b.checkAndInstallMissingTools(ctx, req.Command)
		if err != nil {
			slog.DebugContext(ctx, "failed to auto-install missing tools", "error", err)
		}
	}

	// Add co-author trailer to git commits unless user has disabled it
	if !isNoTrailerSet() {
		req.Command = bashkit.AddCoauthorTrailer(req.Command, "Co-authored-by: Shelley <shelley@exe.dev>")
	}

	display := BashDisplayData{WorkingDir: wd}
	if vm != nil {
		display.WorkingDir = vm.Name() + ":" + wd
	}

	res, execErr := b.executeBashInDir(ctx, req, wd)
	if execErr != nil {
		var exitErr *exec.ExitError
		if errors.As(execErr, &exitErr) && exitErr.ProcessState.Exited() {
			exitCode := exitErr.ExitCode()
			display.ExitCode = &exitCode
		}
		toolOut := llm.ErrorToolOut(execErr)
		toolOut.Display = display
		return toolOut
	}
	out := res.out
	if res.job != nil {
		display.Background = &BashBackgroundDisplay{JobID: res.job.ID, LogPath: res.job.LogPath, PGID: res.job.PID}
		return llm.ToolOut{LLMContent: llm.TextContent(out), Display: display, Backgrounded: !req.Background}
	}
	exitCode := 0
	display.ExitCode = &exitCode
	if chainedCdLeavesDir(bashkit.ChainedCdPaths(req.Command), wd) && b.cdHinted.CompareAndSwap(false, true) {
		out = chainedCdHint(wd) + "\n\n" + out
	}
	return llm.ToolOut{LLMContent: llm.TextContent(out), Display: display}
}

// touchGitDirs tells the git tracker about the directories command runs git
// in, starting from workingDir. Call release once the command exits.
func (b *BashTool) touchGitDirs(command, workingDir string) (release func()) {
	if b.GitTracker == nil {
		return func() {}
	}
	home, _ := os.UserHomeDir() // without one, ~ paths are unknown
	var releases []func()
	for _, dir := range bashkit.GitDirs(command, workingDir, home) {
		releases = append(releases, b.GitTracker.Touch(dir))
	}
	return func() {
		for _, release := range releases {
			release()
		}
	}
}

// chainedCdLeavesDir reports whether any chained `cd <path>` in a command
// (see bashkit.ChainedCdPaths) targets a directory other than workingDir.
// A `cd` to the current directory is a harmless no-op and gets no hint.
// A non-literal path (reported as "") is assumed to leave the directory.
func chainedCdLeavesDir(paths []string, workingDir string) bool {
	for _, p := range paths {
		if p == "" || !cdPathIsCurrentDir(p, workingDir) {
			return true
		}
	}
	return false
}

// chainedCdHint tells the model the one fact it can act on: the cwd it
// will see on the next call, and how to change it.
func chainedCdHint(workingDir string) string {
	return "[shelley: `cd` inside a bash call does not persist; the working directory is still " + workingDir + ". Use change_dir to move.]"
}

func cdPathIsCurrentDir(path, workingDir string) bool {
	return resolvePath(workingDir, path) == filepath.Clean(workingDir)
}

const (
	largeOutputThreshold = 50 * 1024 // 50KB - threshold for saving to file
	firstLinesCount      = 2
	lastLinesCount       = 5
	maxLineLength        = 200 // truncate displayed lines to this length
)

// makeBashCommand returns a job wrapper (see bashJobWrapper) that runs
// command in its own process group, recording its exit status in exitPath
// and its combined output in log. It is deliberately not tied to a
// context: a backgrounded job must outlive the tool call and Shelley.
//
// On a VM, the wrapper runs the command there (see VMJobScript) with the
// same environment, minus this host's SHELLEY_* variables.
func (b *BashTool) makeBashCommand(vm VM, command, wd string, log *os.File, exitPath, privateTmp string) (*exec.Cmd, error) {
	commandEnv := []string{
		"SKETCH=1",     // signal that this has been run by Sketch, sometimes useful for scripts
		"EDITOR=false", // interactive editors won't work
		`GIT_SEQUENCE_EDITOR=echo "To do an interactive rebase, run it in a tmux session." && exit 1`,
	}
	var cmd *exec.Cmd
	if vm != nil {
		argv := vm.Command(VMJobScript, append([]string{wd, command}, commandEnv...)...)
		cmd = exec.Command("bash", append([]string{"-c", vmBashJobWrapper, "shelley-job", exitPath}, argv...)...)
		cmd.Dir = b.dirFor(nil)
	} else {
		cmd = exec.Command("bash", "-c", bashJobWrapper, "shelley-job", command, exitPath)
		cmd.Dir = wd
	}
	cmd.Stdin = nil
	cmd.Stdout = log
	cmd.Stderr = log
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	// Strip any inherited SHELLEY_* vars so we control them explicitly below.
	env := stripShelleyEnv(cmd.Environ())
	if vm == nil {
		env = append(env, commandEnv...)
		env = append(env, b.Env.Environ(cmd.Dir)...)
	}
	cmd.Env = env
	if b.ReadOnly {
		return cmd, b.sandbox(cmd, wd, exitPath, privateTmp)
	}
	return cmd, nil
}

// dirFor is where a command on vm (nil for this host) starts: with a VM the
// conversation's working directory is there, and this host's is HostDir.
func (b *BashTool) dirFor(vm VM) string {
	if vm == nil && b.HostDir != nil {
		return b.HostDir.Get()
	}
	return b.WorkingDir.Get()
}

const (
	// progressMaxBytes is the maximum bytes of output kept in the progress tail buffer.
	progressMaxBytes = 10 * 1024
)

// bashResult is the outcome of a command that finished in the foreground
// (job == nil) or was moved to the background (job != nil).
type bashResult struct {
	out string
	job *BackgroundJob
}

func (b *BashTool) executeBashInDir(ctx context.Context, req bashInput, wd string) (bashResult, error) {
	dir := bashJobDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return bashResult{}, fmt.Errorf("create job dir: %w", err)
	}
	var privateTmp string
	if b.ReadOnly {
		var err error
		privateTmp, err = os.MkdirTemp("", "shelley-readonly-*")
		if err != nil {
			return bashResult{}, fmt.Errorf("create read-only temp dir: %w", err)
		}
		defer os.RemoveAll(privateTmp)
	}
	job := BackgroundJob{
		ID:             newBashJobID(),
		ConversationID: b.Env.ConversationID,
		ToolUseID:      llm.ToolUseID(ctx),
		Command:        req.Command,
	}
	job.LogPath = filepath.Join(dir, job.ID+".log")
	if privateTmp != "" {
		job.ExitPath = filepath.Join(privateTmp, job.ID+".exit")
	} else {
		job.ExitPath = filepath.Join(dir, job.ID+".exit")
	}
	log, err := os.OpenFile(job.LogPath, os.O_WRONLY|os.O_APPEND|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return bashResult{}, fmt.Errorf("create job log: %w", err)
	}
	cmd, err := b.makeBashCommand(req.vm, req.Command, wd, log, job.ExitPath, privateTmp)
	if err != nil {
		log.Close()
		os.Remove(job.LogPath)
		return bashResult{}, err
	}
	// The git tracker watches where the command runs git until it exits,
	// even if that is after it moves to the background.
	releaseGitDirs := func() {}
	if req.vm == nil {
		releaseGitDirs = b.touchGitDirs(req.Command, wd)
	}
	job.StartedAt = time.Now()
	err = cmd.Start()
	log.Close() // the job holds its own descriptor
	if err != nil {
		releaseGitDirs()
		os.Remove(job.LogPath)
		return bashResult{}, fmt.Errorf("command failed: %w", err)
	}
	job.PID = cmd.Process.Pid
	// Read the start time before anything reaps the wrapper, so even a
	// command that exits immediately can still be recorded as a job.
	job.StartTime, err = processStartTime(job.PID)
	if err != nil {
		syscall.Kill(-job.PID, syscall.SIGKILL)
		cmd.Wait()
		releaseGitDirs()
		return bashResult{}, fmt.Errorf("job %s (PGID %d): %w", job.ID, job.PID, err)
	}
	// The notes read this host's memory and disk: a job on a VM is elsewhere.
	notes := b.resourceNotes
	if req.vm != nil {
		notes = nil
	}
	watch := notes.watch(job.PID)
	exited := make(chan struct{})
	go waitBashJob(cmd, job, watch, releaseGitDirs, exited)
	if req.Background {
		return b.background(ctx, job, exited, "Started as")
	}

	stopProgress := func() {}
	if progressFn := llm.GetToolProgress(ctx); progressFn != nil && job.ToolUseID != "" {
		stop, done := make(chan struct{}), make(chan struct{})
		go logProgressLoop(progressFn, job.ToolUseID, bashName, job.LogPath, stop, done)
		stopProgress = func() {
			close(stop)
			<-done
		}
	}

	// A user message waiting for the next model request moves the command
	// out of its way sooner, though a quick command still finishes.
	var waiting bool
	var changed <-chan struct{}
	if b.UserWaiting != nil && !b.ReadOnly && b.userWaitingBackgroundAfter() < b.backgroundAfter() {
		waiting, changed = b.UserWaiting()
	}
	timer := time.NewTimer(b.backgroundAfter())
	defer timer.Stop()
	timeout := timer.C
	if b.ReadOnly {
		timeout = nil // it runs until it exits or the call is cancelled
	}
foreground:
	for {
		after := b.backgroundAfter()
		if waiting {
			after = b.userWaitingBackgroundAfter()
		}
		timer.Reset(time.Until(job.StartedAt.Add(after)))
		select {
		case <-exited:
			break foreground
		case <-ctx.Done():
			syscall.Kill(-job.PID, syscall.SIGKILL)
			<-exited
			break foreground
		case <-changed:
			waiting, changed = b.UserWaiting()
		case <-timeout:
			select {
			case <-changed: // in a race with the timer
				waiting, changed = b.UserWaiting()
				continue
			default:
			}
			stopProgress()
			how := fmt.Sprintf("Still running after %s; moved to", after)
			if waiting {
				how = fmt.Sprintf("Still running after %s with a user message waiting; moved to", time.Since(job.StartedAt).Round(time.Second))
			}
			return b.background(ctx, job, exited, how)
		}
	}
	stopProgress()
	if b.ReadOnly {
		syscall.Kill(-job.PID, syscall.SIGKILL) // whatever it left running
	}

	os.Remove(job.ExitPath)
	out, err := formatForegroundBashLog(job.LogPath)
	if err != nil {
		os.Remove(job.LogPath)
		return bashResult{}, err
	}
	if ctx.Err() != nil {
		// Preserve the cancellation cause so the loop can classify this as
		// an interrupted tool rather than an ordinary failure.
		return bashResult{}, fmt.Errorf("[command cancelled: %w]\n%s", ctx.Err(), out)
	}
	if !cmd.ProcessState.Success() {
		return bashResult{}, fmt.Errorf("[command failed: %w]\n%s", &exec.ExitError{ProcessState: cmd.ProcessState}, out)
	}
	return bashResult{out: out}, nil
}

// jobWaitGuidance is blunt because models tend to `sleep N; tail log`
// instead of ending their turn, which delays the completion notice.
const jobWaitGuidance = `Its output will arrive as a new message that wakes you when the job exits.
What to do now:
- Need its output to continue? END YOUR TURN NOW. Write one line like "Waiting for the job." and stop.
- Have work that doesn't need its output? Do that, then end your turn.
NEVER wait on it. Until it finishes:
- NO sleep, for any duration (` + "`sleep 45; tail <log>`" + ` is exactly the wrong move)
- NO tail, cat, or grep of its log to see if it's done
- NO checking on it with ps, ls, or a loop
After it finishes, read the log freely. Any command you run keeps you busy, so the job's completion cannot wake you until it returns.`

// background hands the still-running job to b.Jobs, which reports its
// completion to the conversation, and describes it for the model.
// how leads the description, e.g. "Started as" or "Still running after 1m0s; moved to".
func (b *BashTool) background(ctx context.Context, job BackgroundJob, exited <-chan struct{}, how string) (bashResult, error) {
	if err := b.Jobs.Background(context.WithoutCancel(ctx), job, exited); err != nil {
		return bashResult{}, fmt.Errorf("background job %s (PGID %d, log %s): %w", job.ID, job.PID, job.LogPath, err)
	}
	var out strings.Builder
	if tail := logTail(job.LogPath, jobNoticeTailLines); tail != "" {
		out.WriteString(tail + "\n")
	}
	fmt.Fprintf(&out, "[%s background job %s (PGID %d). Log: %s\n", how, job.ID, job.PID, job.LogPath)
	out.WriteString(jobWaitGuidance)
	fmt.Fprintf(&out, " Cancel with `kill -- -%d`.]", job.PID)
	return bashResult{out: out.String(), job: &job}, nil
}

// formatForegroundBashLog formats a foreground bash command's log file.
// Small logs are read and removed; large logs are moved into a private 0700
// directory with 0600 permissions and summarized by streaming without loading
// the entire file into memory.
func formatForegroundBashLog(logPath string) (string, error) {
	info, err := os.Stat(logPath)
	if err != nil {
		return "", fmt.Errorf("read command output: %w", err)
	}
	if info.Size() <= largeOutputThreshold {
		content, err := os.ReadFile(logPath)
		os.Remove(logPath)
		if err != nil {
			return "", fmt.Errorf("read command output: %w", err)
		}
		return string(content), nil
	}

	tmpDir, err := os.MkdirTemp("", "shelley-output-")
	if err != nil {
		return "", fmt.Errorf("failed to create temp dir for large output: %w", err)
	}
	outFile := filepath.Join(tmpDir, "output")
	if err := moveOrCopyFile(logPath, outFile); err != nil {
		os.RemoveAll(tmpDir)
		return "", fmt.Errorf("failed to save large output to file: %w", err)
	}
	return summarizeLargeOutputFile(outFile, info.Size())
}

// moveOrCopyFile moves src to dst with 0600 permissions, falling back to a
// streaming copy only on cross-device rename (EXDEV).
func moveOrCopyFile(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return os.Chmod(dst, 0o600)
	} else if !errors.Is(err, syscall.EXDEV) {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		os.Remove(dst)
		return copyErr
	}
	if closeErr != nil {
		os.Remove(dst)
		return closeErr
	}
	return os.Remove(src)
}

// formatForegroundBashOutput formats the output of a foreground bash command for display to the agent.
// If output exceeds largeOutputThreshold, it saves to a file and returns a summary.
func formatForegroundBashOutput(out string) (string, error) {
	if len(out) <= largeOutputThreshold {
		return out, nil
	}

	tmpDir, err := os.MkdirTemp("", "shelley-output-")
	if err != nil {
		return "", fmt.Errorf("failed to create temp dir for large output: %w", err)
	}

	outFile := filepath.Join(tmpDir, "output")
	if err := os.WriteFile(outFile, []byte(out), 0o600); err != nil {
		os.RemoveAll(tmpDir)
		return "", fmt.Errorf("failed to write large output to file: %w", err)
	}
	return summarizeLargeOutputFile(outFile, int64(len(out)))
}

// summarizeLargeOutputFile streams outFile to compute its line count, first lines,
// and last lines without holding the full file or unbounded lines in memory.
func summarizeLargeOutputFile(outFile string, size int64) (string, error) {
	f, err := os.Open(outFile)
	if err != nil {
		return "", fmt.Errorf("open large output file: %w", err)
	}
	defer f.Close()

	// maxLineLength+1 runes fit in at most (maxLineLength+1)*utf8.UTFMax bytes,
	// so capping per-line buffering here preserves exact rune truncation.
	const maxCapture = (maxLineLength + 1) * utf8.UTFMax
	r := bufio.NewReader(f)
	firstLines := make([]string, 0, firstLinesCount)
	lastRing := make([]string, lastLinesCount)
	lineCount := 0

	recordLine := func(buf []byte) {
		truncated := truncateLine(string(buf))
		if lineCount < firstLinesCount {
			firstLines = append(firstLines, truncated)
		}
		lastRing[lineCount%lastLinesCount] = truncated
		lineCount++
	}

	lineBuf := make([]byte, 0, maxCapture)
	endedWithNewline := false
	for {
		chunk, err := r.ReadSlice('\n')
		hasNewline := err == nil
		if hasNewline && len(chunk) > 0 && chunk[len(chunk)-1] == '\n' {
			chunk = chunk[:len(chunk)-1]
		}
		if len(lineBuf) < maxCapture && len(chunk) > 0 {
			take := min(len(chunk), maxCapture-len(lineBuf))
			lineBuf = append(lineBuf, chunk[:take]...)
		}
		if err == bufio.ErrBufferFull {
			continue
		}
		if err != nil && err != io.EOF {
			return "", fmt.Errorf("read large output file: %w", err)
		}
		if hasNewline {
			recordLine(lineBuf)
			lineBuf = lineBuf[:0]
			endedWithNewline = true
			continue
		}
		if len(lineBuf) > 0 || endedWithNewline || lineCount == 0 {
			recordLine(lineBuf)
		}
		break
	}

	// If fewer than 3 lines total, likely binary or single-line output
	if lineCount < 3 {
		return fmt.Sprintf("[output too large (%s, %d lines), saved to: %s]",
			humanizeBytes(size), lineCount, outFile), nil
	}

	var result strings.Builder
	fmt.Fprintf(&result, "[output too large (%s, %d lines), saved to: %s]\n\n",
		humanizeBytes(size), lineCount, outFile)

	// First N lines
	result.WriteString("First lines:\n")
	for i, line := range firstLines {
		fmt.Fprintf(&result, "%5d: %s\n", i+1, line)
	}

	// Last N lines
	result.WriteString("\n...\n\nLast lines:\n")
	startIdx := max(0, lineCount-lastLinesCount)
	for i := startIdx; i < lineCount; i++ {
		fmt.Fprintf(&result, "%5d: %s\n", i+1, lastRing[i%lastLinesCount])
	}

	return result.String(), nil
}

// truncateLine truncates a line to maxLineLength runes, appending "..." if truncated.
func truncateLine(line string) string {
	n := 0
	for i := range line {
		if n == maxLineLength {
			return line[:i] + "..."
		}
		n++
	}
	return line
}

func humanizeBytes(bytes int64) string {
	switch {
	case bytes < 4*1024:
		return fmt.Sprintf("%dB", bytes)
	case bytes < 1024*1024:
		kb := int64(math.Round(float64(bytes) / 1024.0))
		return fmt.Sprintf("%dkB", kb)
	case bytes < 1024*1024*1024:
		mb := int64(math.Round(float64(bytes) / (1024.0 * 1024.0)))
		return fmt.Sprintf("%dMB", mb)
	}
	return "more than 1GB"
}

// shellHasCommand checks whether a command is available inside the
// same bash --login environment that the bash tool uses to run commands.
// This accounts for version managers (uv, mise, direnv, …) that only
// add entries to PATH after shell startup scripts are sourced.
func shellHasCommand(ctx context.Context, name string) bool {
	quoted, err := syntax.Quote(name, syntax.LangBash)
	if err != nil {
		return false
	}
	cmd := exec.CommandContext(ctx, "bash", "--login", "-c", "command -v "+quoted)
	cmd.Stdin = nil
	return cmd.Run() == nil
}

// checkAndInstallMissingTools analyzes a bash command and attempts to automatically install any missing tools.
func (b *BashTool) checkAndInstallMissingTools(ctx context.Context, command string) error {
	commands, err := bashkit.ExtractCommands(command)
	if err != nil {
		return err
	}

	for _, cmd := range commands {
		if _, skip := doNotAttemptToolInstall.Load(cmd); skip {
			continue
		}
		b.checkAndInstallTool(ctx, cmd)
	}
	return nil
}

func (b *BashTool) checkAndInstallTool(ctx context.Context, cmd string) {
	unlock := lockToolInstall(cmd)
	defer unlock()

	if _, skip := doNotAttemptToolInstall.Load(cmd); skip {
		return
	}
	if shellHasCommand(ctx, cmd) {
		doNotAttemptToolInstall.Store(cmd, struct{}{}) // spare future checks
		return
	}
	if err := b.installTool(ctx, cmd); err != nil {
		slog.WarnContext(ctx, "failed to install tool", "tool", cmd, "error", err)
	}
	if ctx.Err() == nil {
		doNotAttemptToolInstall.Store(cmd, struct{}{}) // either it's installed or it's not--either way, we're done with it
	}
}

// Per-command install locks and cache to avoid repeated LLM calls or blocking
// unrelated commands while one tool is being validated/installed.
var (
	toolInstallLocks        sync.Map // map[string]*sync.Mutex
	doNotAttemptToolInstall sync.Map // map[string]struct{}
)

func lockToolInstall(cmd string) func() {
	v, _ := toolInstallLocks.LoadOrStore(cmd, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// validPackageNameRe allows safe package identifiers and rejects leading dashes
// or shell metacharacters.
var validPackageNameRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._+@/-]{0,127}$`)

func isValidPackageName(name string) bool {
	return validPackageNameRe.MatchString(name) && !strings.Contains(name, "..")
}

// autodetectPackageManager returns the first package-manager binary
// found in the login shell environment, or an empty string if none are present.
var autodetectPackageManager = sync.OnceValue(func() string {
	managers := []string{
		"apt", "apt-get", // Debian/Ubuntu
		"brew", "port", // macOS (Homebrew / MacPorts)
		"apk",        // Alpine
		"yum", "dnf", // RHEL/Fedora
		"pacman",          // Arch
		"zypper",          // openSUSE
		"xbps-install",    // Void
		"emerge",          // Gentoo
		"nix-env", "guix", // NixOS / Guix
		"pkg",      // FreeBSD
		"slackpkg", // Slackware
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, m := range managers {
		if shellHasCommand(ctx, m) {
			return m
		}
	}
	return ""
})

// installTool attempts to install a single missing tool using LLM validation and system package manager.
func (b *BashTool) installTool(ctx context.Context, cmd string) error {
	slog.InfoContext(ctx, "attempting to install tool", "tool", cmd)

	packageManager := autodetectPackageManager()
	if packageManager == "" {
		return fmt.Errorf("no known package manager found in PATH")
	}
	// Use LLM to validate and get package name
	if b.LLMProvider == nil {
		return fmt.Errorf("no LLM provider available for tool validation")
	}

	query := fmt.Sprintf(`Do you know this command/package/tool? Is it legitimate, clearly non-harmful, and commonly used? Can it be installed with package manager %s?

Command: %s

- YES: Respond ONLY with the package name used to install it
- NO or UNSURE: Respond ONLY with the word NO`, packageManager, cmd)

	req := &llm.Request{
		Messages: []llm.Message{{
			Role:    llm.MessageRoleUser,
			Content: []llm.Content{llm.StringContent(query)},
		}},
		System: []llm.SystemContent{{
			Type: "text",
			Text: "You are an expert in software developer tools.",
		}},
	}

	svc, err := b.LLMProvider.GetWorkhorseService(b.ModelID)
	if err != nil {
		return fmt.Errorf("failed to validate tool with LLM: %w", err)
	}
	resp, err := svc.Do(llm.WithPurpose(ctx, "tool_install"), req)
	if err != nil {
		return fmt.Errorf("failed to validate tool with LLM: %w", err)
	}

	response := strings.TrimSpace(llm.FirstText(resp))
	if response == "" {
		return fmt.Errorf("empty response from LLM for tool validation")
	}
	if response == "NO" || response == "UNSURE" {
		slog.InfoContext(ctx, "tool installation declined by LLM", "tool", cmd, "response", response)
		return fmt.Errorf("tool %s not approved for installation", cmd)
	}

	packageName := strings.TrimSpace(response)
	if !isValidPackageName(packageName) {
		return fmt.Errorf("invalid package name %q for tool %s", packageName, cmd)
	}

	return b.installPackage(ctx, cmd, packageName, packageManager)
}

func packageInstallArgs(packageManager, packageName string) (updateArgs, installArgs []string, err error) {
	if !isValidPackageName(packageName) {
		return nil, nil, fmt.Errorf("invalid package name: %q", packageName)
	}
	switch packageManager {
	case "apt", "apt-get":
		return []string{"sudo", packageManager, "update"},
			[]string{"sudo", packageManager, "install", "-y", "--", packageName}, nil
	case "brew":
		return nil, []string{"brew", "install", "--", packageName}, nil
	case "apk":
		return []string{"sudo", "apk", "update"},
			[]string{"sudo", "apk", "add", "--", packageName}, nil
	case "yum", "dnf":
		return nil, []string{"sudo", packageManager, "install", "-y", "--", packageName}, nil
	case "pacman":
		return []string{"sudo", "pacman", "-Sy"},
			[]string{"sudo", "pacman", "-S", "--noconfirm", "--", packageName}, nil
	case "zypper":
		return []string{"sudo", "zypper", "refresh"},
			[]string{"sudo", "zypper", "install", "-y", "--", packageName}, nil
	case "xbps-install":
		return []string{"sudo", "xbps-install", "-S"},
			[]string{"sudo", "xbps-install", "-y", "--", packageName}, nil
	case "emerge":
		return nil, []string{"sudo", "emerge", "--", packageName}, nil
	case "nix-env":
		return nil, []string{"nix-env", "-i", "--", packageName}, nil
	case "guix":
		return nil, []string{"guix", "install", "--", packageName}, nil
	case "pkg":
		return []string{"sudo", "pkg", "update"},
			[]string{"sudo", "pkg", "install", "-y", "--", packageName}, nil
	case "slackpkg":
		return []string{"sudo", "slackpkg", "update"},
			[]string{"sudo", "slackpkg", "install", packageName}, nil
	default:
		return nil, nil, fmt.Errorf("unsupported package manager: %s", packageManager)
	}
}

// installPackage handles the actual package installation
func (b *BashTool) installPackage(ctx context.Context, cmd, packageName, packageManager string) error {
	// Install the package (with update command first if needed)
	// TODO: these invocations create zombies when we are PID 1.
	// We should give them the same zombie-reaping treatment as above,
	// if/when we care enough to put in the effort. Not today.
	updateArgs, installArgs, err := packageInstallArgs(packageManager, packageName)
	if err != nil {
		return err
	}

	slog.InfoContext(ctx, "installing tool", "tool", cmd, "package", packageName, "update_command", updateArgs, "install_command", installArgs)

	// Execute the update command first if needed
	if len(updateArgs) > 0 {
		slog.InfoContext(ctx, "updating package cache", "command", updateArgs)
		updateCmdExec := exec.CommandContext(ctx, updateArgs[0], updateArgs[1:]...)
		updateOutput, err := updateCmdExec.CombinedOutput()
		if err != nil {
			slog.WarnContext(ctx, "package cache update failed, proceeding with install anyway", "error", err, "output", string(updateOutput))
		}
	}

	// Execute the install command directly without invoking a shell
	cmdExec := exec.CommandContext(ctx, installArgs[0], installArgs[1:]...)
	output, err := cmdExec.CombinedOutput()
	if err != nil {
		return fmt.Errorf("failed to install %s: %w\nOutput: %s", packageName, err, string(output))
	}

	slog.InfoContext(ctx, "tool installation successful", "tool", cmd, "package", packageName)
	return nil
}
