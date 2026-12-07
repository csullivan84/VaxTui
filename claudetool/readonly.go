package claudetool

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"shelley.exe.dev/client/socketpath"
	"shelley.exe.dev/llm"
)

// A read-only bash tool (BashTool.ReadOnly) is a goal reviewer's: it runs
// checks without changing the work. Its commands run in an OS write sandbox
// (readOnlyArgv: sandbox-exec on macOS, Landlock on Linux) that lets them
// write only temp and cache directories, never move to the background, and
// do not outlive their call. Without a sandbox the tool refuses to run.

const readOnlyBashDescription = `Executes shell commands via bash --login -c, returning combined stdout/stderr.
Shell state (cwd, variables, aliases) does not persist; commands start in the working directory.

This bash is read-only: commands can write only temp and cache directories
($TMPDIR and the user cache), so builds and tests that write into the
working directory fail; say so in your findings. Every command runs in the
foreground until it exits; anything it leaves running is stopped. Do not
stop or signal processes you did not start, and do not touch
$TMPDIR/shelley-jobs: they are the work under review.`

const readOnlyBashInputSchema = `
{
  "type": "object",
  "required": ["command"],
  "properties": {
    "command": {
      "type": "string",
      "description": "Shell to execute"
    }
  }
}
`

var errReadOnlyBackground = errors.New("this bash is read-only and runs every command in the foreground; run it without background")

func (b *BashTool) readOnlyTool() *llm.Tool {
	return &llm.Tool{
		Name:        bashName,
		Description: readOnlyBashDescription,
		InputSchema: llm.MustSchema(readOnlyBashInputSchema),
		Run:         llm.RunJSON(b.run),
	}
}

// sandbox makes cmd, a job wrapper about to start in wd that records its
// exit status in exitPath, run read-only with its own private temp dir.
func (b *BashTool) sandbox(cmd *exec.Cmd, wd, exitPath, privateTmp string) error {
	args, err := readOnlyArgv(cmd.Args, wd, exitPath, privateTmp, b.Env)
	if err != nil {
		return err
	}
	path, err := exec.LookPath(args[0])
	if err != nil {
		return err
	}
	cmd.Path, cmd.Args = path, args
	env := slices.DeleteFunc(cmd.Env, func(kv string) bool {
		return strings.HasPrefix(kv, "SHELLEY_URL=") ||
			strings.HasPrefix(kv, "SHELLEY_PORT=") ||
			strings.HasPrefix(kv, "SHELLEY_SOCKET=") ||
			strings.HasPrefix(kv, "TMPDIR=") ||
			strings.HasPrefix(kv, "TEMP=") ||
			strings.HasPrefix(kv, "TMP=")
	})
	if privateTmp != "" {
		env = append(env, "TMPDIR="+privateTmp)
	}
	cmd.Env = append(env, "GIT_OPTIONAL_LOCKS=0") // git status would write index.lock
	return nil
}

// readOnlyWritable is where a read-only command may write: on Linux, only the
// job's private temp directory, the user cache (build caches), and /dev — never
// blanket /tmp (so sibling shelley-jobs logs and other /tmp files cannot be
// overwritten). Symlinks are resolved since both sandboxes match real paths.
func readOnlyWritable(privateTmp string) []string {
	var dirs []string
	if privateTmp != "" {
		dirs = append(dirs, privateTmp)
	}
	if runtime.GOOS == "linux" {
		dirs = append(dirs, "/dev")
	} else {
		dirs = append(dirs, os.TempDir(), "/tmp", "/dev")
		if runtime.GOOS == "darwin" {
			dirs = append(dirs, "/private/var/folders") // the per-user temp and cache folders
		}
	}
	if cache, err := os.UserCacheDir(); err == nil {
		dirs = append(dirs, cache)
	}
	for i, d := range dirs {
		dirs[i] = realPath(d)
	}
	slices.Sort(dirs)
	return slices.Compact(dirs)
}

// realPath is p with its symlinks resolved, or cleaned if it does not exist.
func realPath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}

// within reports whether path is dir or inside it.
func within(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, "../")
}

// shelleySockets are the sockets a command could reach this Shelley server
// by: its own, its web UI's, and the default `shelley client` falls back to.
func shelleySockets(env ShelleyEnv) []string {
	var socks []string
	for _, s := range []string{env.Socket, env.WebSocket, socketpath.Default()} {
		if s != "" {
			socks = append(socks, filepath.Join(realPath(filepath.Dir(s)), filepath.Base(s)))
		}
	}
	return socks
}
