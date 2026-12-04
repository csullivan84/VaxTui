package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"

	"shelley.exe.dev/claudetool"
)

// sshHostState is what the server keeps for conversations working on SSH
// hosts: the directory of their control masters' sockets and logs, one lock
// per host for starting its master, and (tests) the ssh program.
type sshHostState struct {
	dir     string
	program string
	mu      sync.Mutex
	locks   map[string]*sync.Mutex
}

// sshHostPattern is an SSH destination Shelley accepts: [user@]host, or a
// ~/.ssh/config alias. Neither part starts with "-", so it can't be read as
// an option.
var sshHostPattern = regexp.MustCompile(`^([A-Za-z0-9_][A-Za-z0-9._-]*@)?[A-Za-z0-9][A-Za-z0-9._-]*$`)

// validateSSHHost refuses a destination ssh could misread, and this host's
// own name for itself: ssh_target "localhost" means here.
func validateSSHHost(host string) error {
	if len(host) > 255 || !sshHostPattern.MatchString(host) {
		return fmt.Errorf("%q is not an SSH host: use [user@]host or an alias from ~/.ssh/config", host)
	}
	if strings.EqualFold(host, claudetool.Localhost) {
		return fmt.Errorf("%q is this host: choose this host instead", host)
	}
	return nil
}

func (s *Server) sshProgram() string {
	if s.sshHosts.program != "" {
		return s.sshHosts.program
	}
	return "ssh"
}

// sshHostDir holds the control sockets and logs, readable only by this user.
func (s *Server) sshHostDir() (string, error) {
	dir := s.sshHosts.dir
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return "", err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return "", err
	}
	if stat, ok := info.Sys().(*syscall.Stat_t); !info.IsDir() || !ok || int(stat.Uid) != os.Geteuid() || info.Mode().Perm() != 0o700 {
		return "", fmt.Errorf("SSH state directory %s must be a directory of this user's with mode 0700", dir)
	}
	return dir, nil
}

// sshHostOptions are what Shelley adds to the user's own SSH configuration
// (keys, agent, aliases, ProxyJump): its control master, and failing rather
// than prompting. New host keys are trusted on first use.
func (s *Server) sshHostOptions(host string) ([]string, error) {
	dir, err := s.sshHostDir()
	if err != nil {
		return nil, err
	}
	return []string{
		"-o", "ControlPath=" + filepath.Join(dir, sshHostKey(host)+".ctl"),
		"-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=accept-new",
		"-o", "ConnectTimeout=10", "-o", "ServerAliveInterval=15", "-o", "ServerAliveCountMax=4",
	}, nil
}

// sshHostKey names host's socket and log. A socket path must fit in about
// 100 bytes, and ssh appends 17 more while it creates one: a hash fits.
func sshHostKey(host string) string {
	sum := sha256.Sum256([]byte(host))
	return hex.EncodeToString(sum[:4])
}

func (s *Server) sshHostLock(host string) *sync.Mutex {
	s.sshHosts.mu.Lock()
	defer s.sshHosts.mu.Unlock()
	if s.sshHosts.locks == nil {
		s.sshHosts.locks = map[string]*sync.Mutex{}
	}
	lock := s.sshHosts.locks[host]
	if lock == nil {
		lock = new(sync.Mutex)
		s.sshHosts.locks[host] = lock
	}
	return lock
}

// prepareSSHHost starts host's control master unless it runs. The master
// outlives a restart (the next process reuses it) and exits when idle for
// ControlPersist.
func (s *Server) prepareSSHHost(ctx context.Context, host string) error {
	lock := s.sshHostLock(host)
	lock.Lock()
	defer lock.Unlock()
	options, err := s.sshHostOptions(host)
	if err != nil {
		return err
	}
	check := append(append([]string{"-o", "ControlMaster=no"}, options...), "-O", "check", "--", host)
	if exec.CommandContext(ctx, s.sshProgram(), check...).Run() == nil {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err // the check was cut short: the master may well run
	}
	// No master answers on the socket: one that died (a crash, a reboot)
	// leaves its socket behind, and ssh starts no master where one exists.
	// Only Shelley starts masters, under this lock.
	socket := filepath.Join(s.sshHosts.dir, sshHostKey(host)+".ctl")
	if err := os.Remove(socket); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	logPath := filepath.Join(s.sshHosts.dir, sshHostKey(host)+".log")
	os.Remove(logPath)
	args := append(append([]string{"-o", "ControlMaster=yes", "-o", "ControlPersist=4h"}, options...), "-N", "-f", "-E", logPath, "--", host)
	cmd := exec.CommandContext(ctx, s.sshProgram(), args...)
	// -f leaves the master running: it must not hold pipes of ours.
	cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, nil, nil
	err = cmd.Run()
	log, _ := os.ReadFile(logPath)
	if err != nil {
		return fmt.Errorf("ssh %s: %w: %s", host, err, bytes.TrimSpace(log))
	}
	// Without a master, ssh leaves a plain connection running instead.
	if bytes.Contains(log, []byte("disabling multiplexing")) {
		return fmt.Errorf("ssh %s started no control master: %s", host, bytes.TrimSpace(log))
	}
	return nil
}

// sshHostTarget is an SSH host as a claudetool.VM: commands run there over
// its control master.
type sshHostTarget struct {
	s       *Server
	host    string
	options []string
}

func (t sshHostTarget) Name() string { return t.host }

func (t sshHostTarget) Prepare(ctx context.Context) error { return t.s.prepareSSHHost(ctx, t.host) }

// Command runs `bash -c script shelley args...` there. Only Shelley starts
// masters: one started by a command would hold that command's output open.
func (t sshHostTarget) Command(script string, args ...string) []string {
	argv := append([]string{t.s.sshProgram(), "-o", "ControlMaster=no"}, t.options...)
	return append(argv, "-T", "--", t.host, shellJoin(append([]string{"bash", "-c", script, "shelley"}, args...)))
}

func (s *Server) sshHostTarget(host string) (sshHostTarget, error) {
	options, err := s.sshHostOptions(host)
	return sshHostTarget{s: s, host: host, options: options}, err
}

// shellJoin quotes args for a POSIX shell.
func shellJoin(args []string) string {
	quoted := make([]string, len(args))
	for i, arg := range args {
		quoted[i] = "'" + strings.ReplaceAll(arg, "'", `'\''`) + "'"
	}
	return strings.Join(quoted, " ")
}

// checkSSHHostDir connects to host and checks that dir is a directory there.
func (s *Server) checkSSHHostDir(ctx context.Context, host, dir string) error {
	target, err := s.sshHostTarget(host)
	if err != nil {
		return err
	}
	if err := target.Prepare(ctx); err != nil {
		return fmt.Errorf("could not reach %s: %w", host, err)
	}
	argv := target.Command(`[ -d "$1" ] || exit 44`, dir)
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Stderr = &stderr
	err = cmd.Run()
	var exitErr *exec.ExitError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &exitErr) && exitErr.ExitCode() == 44:
		return fmt.Errorf("%s has no directory %s", host, dir)
	default:
		return fmt.Errorf("could not check %s on %s: %w: %s", dir, host, err, bytes.TrimSpace(stderr.Bytes()))
	}
}

// conversationMachine is where conversation id's tools work: the SSH host
// its root was moved to, as a claudetool.VM, with its working directory on
// this host and the system prompt block that describes it; a nil VM for
// this host.
func (s *Server) conversationMachine(ctx context.Context, id, cwd string) (claudetool.VM, string, string, error) {
	host, err := s.db.GetConversationSSHHost(ctx, id)
	if err != nil || host == nil {
		return nil, "", "", err
	}
	target, err := s.sshHostTarget(host.Host)
	if err != nil {
		return nil, "", "", err
	}
	return target, host.HostDir, sshHostPrompt(host.Host, cwd, host.HostDir), nil
}

// sshHostPrompt tells a conversation on an SSH host (or its subagent) that
// its work happens there, which its bash, patch and change_dir calls target,
// while its tools run here. It amends what the stored system prompt says
// about this machine and the working directory. Adapted from upstream's
// <project_vm> block for a shared SSH host.
func sshHostPrompt(host, dir, hostDir string) string {
	return fmt.Sprintf(`
<ssh_host>
This conversation's work happens on the machine %[1]q, reached over SSH with this host's own SSH configuration. The agent loop and your tools run on the Shelley host, so every bash, patch and change_dir call says which machine with ssh_target. Each machine has its own working directory, which change_dir with its ssh_target moves:
- ssh_target "%[1]s": runs over ssh on %[1]s, in your working directory there, which starts as %[2]s; patch paths are paths on %[1]s. This is the conversation's working directory. Use it for ALL the work: reading and editing files, git, builds, tests, servers, package installs.
- ssh_target "localhost": runs here, on the Shelley host. Use it only for Shelley's API, copying files to or from %[1]s, and files for read_image, output_iframe, or message_user, which always read files here. Never do the work here, even where the same path exists on this host.

- Read the repository's AGENTS.md (and similar guidance) on %[1]s before changing anything: guidance files and skills listed elsewhere in this prompt come from this host.
- Your working directory here starts as %[3]s. To look at or send a file from %[1]s, copy it here first (ssh_target "localhost": `+"`scp %[1]s:FILE %[3]s/`"+`), then use read_image, output_iframe, or a message_user attachment. Files the user uploads arrive on this host; copy them over with `+"`scp FILE %[1]s:DIR/`"+`.
- The browser runs on this host; to browse a port on %[1]s, forward it (ssh_target "localhost": `+"`ssh -fN -L LOCALPORT:localhost:PORT %[1]s`"+`) and open http://localhost:LOCALPORT.
- %[1]s may run other work and services: don't disturb files, ports, processes, or services you didn't start, and ask before changing anything shared.
- Run long commands in bash's background mode, or in tmux there.
- If %[1]s can't be reached, the call's error says why: retry, or report it. Never fall back to doing the work on this host.
</ssh_host>
`, host, dir, hostDir)
}
